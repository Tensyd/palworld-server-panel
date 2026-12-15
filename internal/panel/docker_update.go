package panel

import (
	"errors"
	"fmt"
	"log"
	"os"
	"time"
)

func currentMarker(marker, state object) bool {
	if id := text(marker["request_id"]); id != "" {
		return id == text(state["request_id"])
	}
	requested := parseTime(state["requested_at"])
	return !requested.IsZero() && !parseTime(marker["updated_at"]).Before(requested)
}

func (p *Panel) startDockerUpdate() (string, error) {
	lock, err := p.acquire("docker-update")
	if err != nil {
		return "", err
	}
	launched := false
	defer func() {
		if !launched {
			lock.Close()
		}
	}()
	if optional(p.updateFile)["running"] == true {
		return "", errBusy
	}
	running, err := p.running()
	if err != nil {
		return "", err
	}
	if running && p.status()["ready"] != true {
		return "", errors.New("游戏容器尚未就绪，请等待安装或启动结束")
	}
	t := newTask(p.updateFile, p.updateLog, "checking")
	if err = p.detect(t); err != nil {
		return "", t.finish("", "", err)
	}
	if t.data["update_available"] != true {
		msg := text(t.data["message"])
		if err = t.finish("idle", msg, nil); err != nil {
			return "", err
		}
		return "", errors.New(msg)
	}
	id := randomID()
	t.data["request_id"], t.data["operation_id"], t.data["requested_at"] = id, id, now()
	t.data["target_manifest"], t.data["initially_running"] = t.data["latest_manifest"], running
	t.data["phase"], t.data["message"] = "running", "准备一致的更新前备份"
	if err = t.save(); err != nil {
		return "", err
	}
	launched = true
	p.jobs.Go(func() { defer lock.Close(); p.runDockerUpdate(t, false) })
	return "更新任务已在后台启动，完成后会核对目标清单", nil
}

// A running worker holds the file lock. Only an orphaned request can be
// resumed here. Never issue SteamCMD a second time during reconciliation.
func (p *Panel) resumeDockerUpdate() {
	lock, err := p.acquire("docker-update")
	if err != nil {
		return
	}
	state := optional(p.updateFile)
	if state["running"] != true {
		lock.Close()
		return
	}
	t := &task{file: p.updateFile, log: p.updateLog, data: state}
	steps, _ := state["steps"].([]any)
	for _, step := range steps {
		if entry, ok := step.(object); ok {
			t.steps = append(t.steps, entry)
		}
	}
	p.jobs.Go(func() { defer lock.Close(); p.runDockerUpdate(t, true) })
}

func (p *Panel) requestDockerUpdate(t *task) error {
	if err := p.beforeUpdate(t, t.data["initially_running"] == true); err != nil {
		return err
	}
	mode := "update"
	if t.data["repair_required"] == true {
		mode = "validate"
	}
	request := object{
		"mode": mode, "request_id": t.data["request_id"], "requested_at": t.data["requested_at"],
		"target_manifest": t.data["target_manifest"], "keep_stopped": t.data["initially_running"] == false,
	}
	if err := t.step("update", "active", "正在启动 SteamCMD"); err != nil {
		return err
	}
	if err := saveJSON(p.updateRequest, request); err != nil {
		return err
	}
	return p.action("start")
}

func (p *Panel) waitDockerUpdate(t *task) error {
	target := first(text(t.data["target_manifest"]), text(t.data["latest_manifest"]))
	started := parseTime(first(text(t.data["started_at"]), text(t.data["requested_at"])))
	if target == "" || started.IsZero() {
		return errors.New("更新记录缺少目标清单或开始时间")
	}
	deadline := started.Add(seconds("PALWORLD_UPDATE_TIMEOUT_SECONDS", 2700))
	last := ""
	// A panel can stay offline longer than the timeout after SteamCMD has
	// already finished. Check the durable result once before timing out.
	for {
		marker := optional(p.marker)
		if currentMarker(marker, t.data) {
			if marker["phase"] == "failed" || marker["fallback_used"] == true {
				return errors.New(first(text(marker["message"]), "SteamCMD 更新失败") + " " + text(marker["steamcmd_detail"]))
			}
			local := p.localManifest()
			if marker["update_success"] == true {
				if !local.complete() || local.id != target {
					return fmt.Errorf("SteamCMD 返回成功，但本地清单为 %s（StateFlags=%s），目标为 %s", local.id, local.flags, target)
				}
				t.data["local_manifest"], t.data["local_buildid"] = target, local.build
				t.data["update_available"], t.data["repair_required"] = false, false
				if err := t.step("update", "done", "目标清单已安装并验证"); err != nil {
					return err
				}
				return t.run("start", "恢复容器原状态", func() error { return p.restoreRunning(t.data["initially_running"] == true) })
			}
			if running, err := p.running(); err == nil && !running && !exists(p.updateRequest) {
				return errors.New("更新容器已停止，目标版本尚未验证")
			}
			msg := text(marker["message"])
			for _, line := range tail(p.steamLog, 10) {
				if progress := progressMessage(line); progress != "" {
					msg = progress
				}
			}
			if msg != "" && msg != last {
				if err := t.step("update", "active", msg); err != nil {
					return err
				}
				last = msg
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return errors.New("容器更新超时，未验证目标版本")
		}
		time.Sleep(min(2*time.Second, remaining))
	}
}

func (p *Panel) runDockerUpdate(t *task, resume bool) {
	var err error
	initial, known := t.data["initially_running"].(bool)
	if !resume {
		err = p.requestDockerUpdate(t)
	} else if !known || t.data["phase"] == "checking" {
		err = errors.New("面板在检查更新时退出，请重试")
	} else if !currentMarker(optional(p.marker), t.data) {
		if running, stateErr := p.running(); stateErr == nil && !running {
			err = errors.New("更新在启动容器前中断")
		}
	}
	if err == nil {
		err = p.waitDockerUpdate(t)
	}
	if err != nil && known {
		if id := text(t.data["request_id"]); id != "" && optional(p.updateRequest)["request_id"] == id {
			_ = os.Remove(p.updateRequest)
		}
		recoverErr := p.restoreRunning(initial)
		t.data["recovery"] = object{"attempted": true, "success": recoverErr == nil, "message": text(recoverErr)}
		err = errors.Join(err, recoverErr)
	}
	if err = t.finish("complete", "SteamCMD 更新完成，已核对目标清单和容器状态", err); err != nil {
		log.Print(err)
	}
	p.audit("", "update.apply", err == nil, object{"message": t.data["message"], "backup_id": t.data["backup_id"]})
}
