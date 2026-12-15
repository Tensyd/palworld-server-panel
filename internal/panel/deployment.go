package panel

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type modJob struct {
	ID            string    `json:"id"`
	Running       bool      `json:"running"`
	Success       *bool     `json:"success"`
	Steps         []modStep `json:"steps"`
	Message       string    `json:"message"`
	WasRunning    bool      `json:"was_running"`
	ServerRunning bool      `json:"server_running"`
	Started       string    `json:"started_at"`
	Finished      string    `json:"finished_at,omitempty"`
	IP            string    `json:"source_ip"`
	Backup        string    `json:"backup_id,omitempty"`
	RolledBack    bool      `json:"rolled_back,omitempty"`
}
type modStep struct {
	Name    string `json:"step"`
	Success *bool  `json:"success"`
	Message string `json:"message"`
}

type modOperation struct {
	ID         string   `json:"id"`
	WasRunning bool     `json:"was_running"`
	Official   []string `json:"old_official"`
}

func cloneUnmanaged(source, target string) error {
	return filepath.WalkDir(source, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		dest := path(target, rel)
		switch {
		case d.IsDir():
			return makedir(dest)
		case d.Type()&os.ModeSymlink != 0:
			link, err := os.Readlink(name)
			if err != nil {
				return err
			}
			return os.Symlink(link, dest)
		case d.Type().IsRegular():
			if os.Link(name, dest) != nil {
				return copyFile(name, dest)
			}
			return nil
		default:
			return invalid("MOD 目录包含特殊文件")
		}
	})
}

func (p *Panel) prepareMods(c *catalog, job *modJob) error {
	if err := safeDir(p.game, p.pakDir); err != nil {
		return err
	}
	if err := os.Mkdir(p.modTxn, 0755); err != nil {
		return err
	}
	op := modOperation{ID: job.ID, WasRunning: job.WasRunning, Official: []string{}}
	for _, group := range []map[string]*modEntry{c.Mods, c.Trash} {
		for _, entry := range group {
			if entry.Legacy == "official" {
				if !validName(entry.Subdir) {
					return invalid("旧版 MOD 目录无效")
				}
				op.Official = append(op.Official, entry.Subdir)
				if err := p.adopt(c, entry); err != nil {
					return err
				}
			}
		}
	}
	if err := saveJSON(path(p.modTxn, "operation.json"), op); err != nil {
		return err
	}
	next := path(p.modTxn, "next")
	if err := makedir(next); err != nil {
		return err
	}
	owned := map[string]bool{}
	for _, target := range c.Deployed {
		for _, name := range target.Files {
			owned[name] = true
		}
	}
	files, err := entriesIfPresent(p.pakDir)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, file := range files {
		name := file.Name()
		if owned[name] {
			continue
		}
		if err = cloneUnmanaged(path(p.pakDir, name), path(next, name)); err != nil {
			return err
		}
		used[strings.ToLower(name)] = true
	}
	for id := range c.desired() {
		e := c.Mods[id]
		source, err := p.modFiles(e)
		if err != nil {
			return err
		}
		for _, name := range e.Files {
			key := strings.ToLower(name)
			if used[key] {
				return invalid("MOD 文件名冲突：" + name)
			}
			used[key] = true
			destination := path(next, name)
			if err = copyFile(path(source, name), destination); err != nil {
				return err
			}
			if err = os.Chmod(destination, 0644); err != nil {
				return err
			}
		}
	}
	return syncDir(next)
}

func (p *Panel) swapMods() error {
	if err := makedir(filepath.Dir(p.pakDir)); err != nil {
		return err
	}
	var op modOperation
	if err := readJSON(path(p.modTxn, "operation.json"), &op); err != nil {
		return err
	}
	previous := exists(p.pakDir)
	if err := saveJSON(path(p.modTxn, "swapping.json"), object{"previous_exists": previous}); err != nil {
		return err
	}
	if previous {
		if err := os.Rename(p.pakDir, path(p.modTxn, "previous")); err != nil {
			return err
		}
	}
	if err := os.Rename(path(p.modTxn, "next"), p.pakDir); err != nil {
		return err
	}
	if len(op.Official) > 0 {
		archive := path(p.modTxn, "previous-official")
		if err := makedir(archive); err != nil {
			return err
		}
		for _, name := range op.Official {
			if !validName(name) {
				return invalid("MOD 目录无效")
			}
			if err := os.Rename(path(p.workshop, name), path(archive, name)); err != nil {
				return err
			}
		}
	}
	return syncDir(filepath.Dir(p.pakDir))
}

func (p *Panel) rollbackMods() error {
	if err := safeDir(p.game, p.modTxn); err != nil {
		return err
	}
	if !exists(path(p.modTxn, "swapping.json")) {
		return nil
	}
	if err := p.restoreRunning(false); err != nil {
		return err
	}
	var marker struct {
		Previous *bool `json:"previous_exists"`
	}
	if err := readJSON(path(p.modTxn, "swapping.json"), &marker); err != nil {
		return err
	}
	if marker.Previous == nil {
		return errors.New("缺少部署前目录记录")
	}
	previous := path(p.modTxn, "previous")
	// If previous has already been renamed back, a retry must leave it alone.
	if directory(previous) || (!*marker.Previous && !exists(path(p.modTxn, "next"))) {
		if exists(p.pakDir) {
			if err := os.Rename(p.pakDir, path(p.modTxn, "rejected-"+randomID())); err != nil {
				return err
			}
		}
		if directory(previous) {
			if err := os.Rename(previous, p.pakDir); err != nil {
				return err
			}
		}
	}
	old := path(p.modTxn, "previous-official")
	pkgs, err := entriesIfPresent(old)
	if err != nil {
		return err
	}
	for _, pkg := range pkgs {
		if err = os.Rename(path(old, pkg.Name()), path(p.workshop, pkg.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (p *Panel) modStep(job *modJob, name, message string, success *bool) error {
	step := modStep{name, success, message}
	for i := range job.Steps {
		if job.Steps[i].Name == name {
			job.Steps[i] = step
			return saveJSON(p.job, job)
		}
	}
	job.Steps = append(job.Steps, step)
	return saveJSON(p.job, job)
}

func (p *Panel) deploy(job *modJob, c *catalog) error {
	step := func(name, message string, run func() error) error {
		if err := p.modStep(job, name, message, nil); err != nil {
			return err
		}
		err := run()
		ok := err == nil
		if !ok {
			message = err.Error()
		}
		if name == "backup" && job.Backup != "" {
			message = job.Backup
		}
		return errors.Join(err, p.modStep(job, name, message, &ok))
	}
	if err := step("prepare", "检查 MOD 文件与目标目录", func() error { return p.prepareMods(c, job) }); err != nil {
		return err
	}
	if job.WasRunning {
		if err := step("save", "请求游戏保存", func() error {
			result := p.rcon.Run("Save", false)
			if !result.Success {
				return errors.New("游戏未确认保存，已取消部署：" + result.Message)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if err := step("stop", "确认游戏停止", func() error { return p.restoreRunning(false) }); err != nil {
		return err
	}
	if err := step("backup", "备份当前世界", func() error {
		if len(worlds(p.active)) == 0 {
			return nil
		}
		backup, err := p.backup("before-mod-restart")
		job.Backup = text(backup["id"])
		return err
	}); err != nil {
		return err
	}
	if err := step("deploy", "切换部署目录", p.swapMods); err != nil {
		return err
	}
	if err := step("start", "恢复原服务状态", func() error { return p.resumeAfterSwap(job.WasRunning, true) }); err != nil {
		return err
	}
	c.Deployed, c.Applied, c.LastOperation = c.desired(), now(), job.ID
	return saveJSON(p.catalog, c)
}

func (p *Panel) runDeployment(lock *os.File, job modJob, c *catalog) {
	defer lock.Close()
	var err error
	if c != nil {
		err = p.deploy(&job, c)
	} else {
		err = errors.New("面板上次在部署时退出")
	}
	committed := err == nil || (job.ID != "" && optional(p.catalog)["last_operation"] == job.ID)
	if committed {
		job.Message = "MOD 已部署，服务器保持停止"
		if job.WasRunning {
			job.Message = "MOD 已部署，服务器已恢复运行"
		}
		err = p.restoreRunning(job.WasRunning)
	} else {
		job.Message = err.Error()
		if exists(p.modTxn) {
			_ = p.modStep(&job, "rollback", "正在恢复原 MOD 文件", nil)
			err = p.rollbackMods()
			if err == nil {
				job.RolledBack = true
			}
		} else {
			err = nil
		}
		if err == nil {
			err = p.restoreRunning(job.WasRunning)
		}
		if job.RolledBack && err == nil {
			done := true
			_ = p.modStep(&job, "rollback", "已恢复原 MOD 文件和服务状态", &done)
			job.Message += "。已恢复原 MOD 文件和服务状态"
		}
	}
	if err == nil && exists(p.modTxn) {
		err = finishTransaction(p.modTxn)
	}
	if err != nil {
		job.Message += "。恢复或清理失败：" + err.Error()
	}
	if committed && err == nil && c != nil {
		if cleanup := p.cleanPackages(c); cleanup != nil {
			log.Printf("MOD cleanup: %v", cleanup)
		}
	}
	success := committed && err == nil
	job.Success, job.Running, job.Finished = &success, false, now()
	job.ServerRunning = p.status()["running"] == true
	if err = saveJSON(p.job, job); err != nil {
		log.Printf("MOD job: %v", err)
	}
	p.audit(job.IP, "mods.apply_restart", success, object{"message": job.Message, "backup_id": job.Backup, "running": job.ServerRunning, "rolled_back": job.RolledBack})
}

func (p *Panel) launchDeployment(ip string) (modJob, error) {
	lock, err := p.acquire("mods-recovery")
	if err != nil {
		return modJob{}, err
	}
	var job modJob
	var c *catalog
	launched := false
	defer func() {
		if !launched {
			lock.Close()
		}
	}()
	if exists(p.modTxn) || optional(p.job)["running"] == true {
		if err = readJSON(p.job, &job); err != nil || job.ID == "" {
			return job, errors.New("找不到待恢复的 MOD 部署记录")
		}
		job.Message = "正在恢复上一次部署"
	} else {
		if !regular(path(p.game, "PalServer.sh")) {
			return job, invalid("请等待 Palworld 安装完成后再部署 MOD")
		}
		if c, err = p.loadCatalog(); err != nil {
			return job, err
		}
		if len(p.pending(c)) == 0 {
			return job, invalid("没有待部署的 MOD 变更")
		}
		running, err := p.running()
		if err != nil {
			return job, err
		}
		if running && p.status()["running"] != true {
			return job, invalid("Palworld 正在启动或停止，请稍后重试")
		}
		job = modJob{ID: randomID(), IP: ip, WasRunning: running, ServerRunning: running, Started: now(), Steps: []modStep{}, Message: "正在应用 MOD 变更"}
	}
	job.Running, job.Success = true, nil
	if err = saveJSON(p.job, job); err != nil {
		return job, err
	}
	snapshot := job
	snapshot.Steps = slices.Clone(job.Steps)
	launched = true
	p.jobs.Go(func() { p.runDeployment(lock, job, c) })
	return snapshot, nil
}
