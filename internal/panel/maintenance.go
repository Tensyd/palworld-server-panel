package panel

import (
	"errors"
	"log"
	"net/http"
	"os"
	"time"
)

// Install and update workers publish the same progress format. All steps are
// persisted atomically so the browser can reconnect during a long download.
type task struct {
	file, log string
	data      object
	steps     []object
}

func newTask(file, logPath, phase string) *task {
	return &task{file: file, log: logPath, steps: []object{}, data: object{
		"running": true, "phase": phase, "started_at": now(), "finished_at": "", "success": nil,
	}}
}

func (t *task) save() error {
	t.data["steps"] = t.steps
	return saveJSON(t.file, t.data)
}

func (t *task) step(name, status, message string) error {
	entry := object{"name": name, "status": status, "message": message, "time": now()}
	t.data["message"] = message
	for i, existing := range t.steps {
		if existing["name"] == name {
			t.steps[i] = entry
			return t.save()
		}
	}
	t.steps = append(t.steps, entry)
	return t.save()
}

func (t *task) run(name, message string, fn func() error) error {
	if err := t.step(name, "active", message); err != nil {
		return err
	}
	if err := fn(); err != nil {
		_ = t.step(name, "error", err.Error())
		return err
	}
	return t.step(name, "done", message)
}

func (t *task) finish(phase, message string, err error) error {
	t.data["running"], t.data["finished_at"], t.data["success"] = false, now(), err == nil
	if err != nil {
		phase, message = "failed", err.Error()
	}
	t.data["phase"], t.data["message"] = phase, message
	_ = appendLine(t.log, now()+" "+message)
	if err != nil {
		return errors.Join(err, t.step("failed", "error", message))
	}
	if phase == "complete" {
		return t.step("complete", "done", message)
	}
	return t.save()
}

func parseTime(raw any) time.Time {
	for _, format := range []string{time.RFC3339Nano, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(format, text(raw)); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (p *Panel) recoverPending() {
	if exists(p.saveTxn) {
		if lock, err := p.acquire("saves-recovery"); err == nil {
			p.jobs.Go(func() {
				defer lock.Close()
				if !exists(p.saveTxn) {
					return
				}
				err := p.undoSwitch()
				p.audit("", "saves.recovery", err == nil, object{"message": text(err)})
				if err != nil {
					log.Printf("save recovery: %v", err)
				}
			})
		}
	}
	if optional(p.job)["running"] == true {
		lock, err := p.acquire("mods-recovery")
		if err == nil {
			var job modJob
			if readJSON(p.job, &job) == nil && job.Running && job.ID != "" {
				p.jobs.Go(func() { p.runDeployment(lock, job, nil) })
			} else {
				lock.Close()
			}
		}
	}
	if p.docker != nil && optional(p.updateFile)["running"] == true {
		p.resumeDockerUpdate()
	}
}

func (p *Panel) systemdTask(file string, services ...string) object {
	state := optional(file)
	states := make([]string, len(services))
	active := false
	known := true
	for i, name := range services {
		states[i] = unitState(name)
		active = active || busy(states[i])
		known = known && states[i] != ""
	}
	if state["running"] == true && !active && known && time.Since(parseTime(state["started_at"])) >= seconds("PANEL_UPDATE_STALE_GRACE_SECONDS", 90) {
		// A CLI worker also owns the lock but need not belong to a unit.
		if lock, err := p.acquire("reconcile"); err == nil {
			current := optional(file)
			if current["running"] == true && current["started_at"] == state["started_at"] {
				msg := "后台进程已退出但没有写入结果，请查看任务日志后重试"
				current["running"], current["phase"], current["success"], current["message"], current["finished_at"] = false, "failed", false, msg, now()
				steps, _ := current["steps"].([]any)
				current["steps"] = append(steps, object{"name": "failed", "status": "error", "message": msg, "time": now()})
				if err = saveJSON(file, current); err != nil {
					log.Print(err)
				}
			}
			state = current
			lock.Close()
		}
	}
	state["backend"], state["service_active"] = "systemd", active
	if len(states) > 1 {
		state["auto_service_active"] = busy(states[1])
	}
	return state
}

func (p *Panel) updateStatus() object {
	if p.docker == nil {
		state := p.systemdTask(p.updateFile, p.updateService, p.autoService)
		state["timer_active"] = unitState(p.timer) == "active"
		state["log_tail"] = tail(p.updateLog, 80)
		return state
	}
	p.recoverPending()
	state := optional(p.updateFile)
	state["backend"], state["timer_active"], state["service_active"], state["auto_update_enabled"] = "docker", false, false, false
	lines := tail(p.updateLog, 60)
	if steam := tail(p.steamLog, 80); len(steam) > 0 {
		lines = append(lines, "--- SteamCMD update diagnostics ---")
		lines = append(lines, steam...)
	}
	lines = append(lines, p.logs(40)...)
	state["log_tail"] = lines[max(0, len(lines)-180):]
	return state
}

func (p *Panel) startServiceTask(action string) (string, error) {
	if p.docker != nil {
		if action == "update.apply" {
			return p.startDockerUpdate()
		}
		return "", errors.New("Docker 模式请通过 docker compose 管理安装和修复")
	}
	lock, err := p.acquire(action)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	unit := p.installService
	if action == "update.apply" {
		unit = p.updateService
		if busy(unitState(p.autoService)) || busy(unitState(p.updateService)) {
			return "", errors.New("更新任务正在运行")
		}
		previous := optional(p.updateFile)
		if previous["running"] == true {
			return "", errors.New("更新任务正在运行，请稍后重试")
		}
		if previous["update_available"] != true {
			return "", errors.New("当前没有检测到可用更新，请先点击检查更新")
		}
	} else {
		if busy(unitState(unit)) {
			return "", errors.New("安装任务正在运行")
		}
		requested := "repair"
		if action == "install.palworld" {
			requested = "install-palworld"
		}
		if err := saveJSON(p.installRequest, object{"action": requested, "requested_at": now()}); err != nil {
			return "", err
		}
	}
	if _, err = systemctl(true, "--no-block", "start", unit); err != nil {
		return "", err
	}
	return "任务已在后台启动", nil
}

func (p *Panel) maintenanceRoutes(mux *http.ServeMux) {
	for _, group := range []string{"install", "update"} {
		status := p.updateStatus
		actions := []string{"check", "apply"}
		if group == "install" {
			status = p.installStatus
			actions = []string{"check", "palworld", "repair"}
		}
		mux.HandleFunc("GET /api/"+group+"/status", func(w http.ResponseWriter, r *http.Request) {
			reply(w, 200, object{"success": true, "status": status()})
		})
		for _, verb := range actions {
			action := group + "." + verb
			mux.HandleFunc("POST /api/"+group+"/"+verb, func(w http.ResponseWriter, r *http.Request) {
				code := 200
				var msg string
				var err error
				switch action {
				case "update.check":
					msg, err = p.update("check")
				case "install.check":
					msg, err = p.checkInstall()
				default:
					msg, err = p.startServiceTask(action)
					code = 202
				}
				if err != nil {
					msg = err.Error()
					if code == 202 || errors.Is(err, errBusy) {
						code = 409
					} else {
						code = 500
					}
				}
				p.audit(clientIP(r), action, err == nil, object{"message": msg})
				reply(w, code, object{"success": err == nil, "message": msg, "status": status()})
			})
		}
	}
}

func (p *Panel) workerLock(action string) (*os.File, error) {
	// systemctl --no-block may start the oneshot before the HTTP handler
	// releases its lock. Wait only for the short hand-off.
	deadline := time.Now().Add(3 * time.Second)
	for {
		f, err := p.acquire(action)
		if !errors.Is(err, errBusy) || time.Now().After(deadline) {
			return f, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}
