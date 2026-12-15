package panel

import (
	"errors"
	"fmt"
	"os"
	"time"
)

func (p *Panel) update(mode string) (string, error) {
	var lock *os.File
	var err error
	if mode == "check" {
		lock, err = p.acquire("update-check")
	} else {
		lock, err = p.workerLock("update")
	}
	if err != nil {
		return "", err
	}
	defer lock.Close()
	t := newTask(p.updateFile, p.updateLog, "checking")
	if err = p.detect(t); err != nil {
		return "", t.finish("", "", err)
	}
	msg := text(t.data["message"])
	if mode == "check" || (mode == "auto" && t.data["auto_update_enabled"] != true) {
		if mode == "auto" {
			msg += "，自动更新已关闭"
		}
		return msg, t.finish("checked", msg, nil)
	}
	if t.data["update_available"] != true {
		return msg, t.finish("idle", msg, nil)
	}
	if p.docker != nil {
		return "", t.finish("", "", errors.New("容器更新请从管理面板发起"))
	}
	if err = p.applyUpdate(t); err != nil {
		return "", t.finish("", "", err)
	}
	msg = "已完成更新并核对目标清单"
	return msg, t.finish("complete", msg, nil)
}

func (p *Panel) countdown(t *task) error {
	minutes := integer("AUTO_UPDATE_WARN_MINUTES", 10)
	if minutes == 0 || len(parsePlayers(p.rcon.Run("ShowPlayers", false).Response)) == 0 {
		return t.step("notify", "done", "跳过广播倒计时")
	}
	remaining := minutes * 60
	points := []int{60, 30, 10}
	if minutes >= 10 {
		points = append([]int{minutes * 60, 300}, points...)
	} else if minutes >= 5 {
		points = append([]int{minutes * 60}, points...)
	}
	for _, left := range points {
		time.Sleep(time.Duration(remaining-left) * time.Second)
		remaining = left
		words := fmt.Sprintf("%d seconds", left)
		if left == 60 {
			words = "1 minute"
		} else if left > 60 {
			words = fmt.Sprintf("%d minutes", left/60)
		}
		message := "Palworld server update in " + words
		if err := t.step("notify", "active", message); err != nil {
			return err
		}
		reply := p.rcon.Run("Broadcast "+message, true)
		_ = appendLine(t.log, now()+" "+message+" "+reply.Message)
	}
	time.Sleep(time.Duration(remaining) * time.Second)
	return t.step("notify", "done", "倒计时结束")
}

func (p *Panel) beforeUpdate(t *task, running bool) error {
	if running {
		if p.docker == nil {
			if err := p.countdown(t); err != nil {
				return err
			}
		}
		if err := t.step("save", "active", "正在保存当前世界"); err != nil {
			return err
		}
		saved := p.rcon.Run("Save", false)
		if !saved.Success && (p.docker != nil || flag("RCON_SAVE_REQUIRED", false)) {
			return fmt.Errorf("RCON save failed: %s", saved.Message)
		}
		msg := "游戏已确认保存"
		if saved.Success {
			time.Sleep(5 * time.Second)
		} else {
			msg = "跳过 RCON 保存，停服后备份磁盘存档：" + saved.Message
		}
		if err := t.step("save", "done", msg); err != nil {
			return err
		}
	} else {
		if err := t.step("save", "done", "游戏已停止"); err != nil {
			return err
		}
	}
	if err := t.run("stop", "确认游戏停止", func() error { return p.restoreRunning(false) }); err != nil {
		return err
	}
	if err := t.step("backup", "active", "正在备份当前世界"); err != nil {
		return err
	}
	backup, err := p.backupIfPresent("before-update")
	if err != nil {
		return err
	}
	t.data["backup_id"] = text(backup["id"])
	return t.step("backup", "done", first(text(backup["id"]), "尚无世界存档"))
}

func (p *Panel) applyUpdate(t *task) (err error) {
	running, err := p.running()
	if err != nil {
		return err
	}
	t.data["initially_running"], t.data["phase"] = running, "running"
	target := text(t.data["latest_manifest"])
	if target == "" {
		return errors.New("未获取到目标清单")
	}
	defer func() {
		if err == nil || !running {
			return
		}
		recovery := p.restoreRunning(true)
		state, msg := "done", "已恢复游戏服务"
		if recovery != nil {
			state, msg = "error", recovery.Error()
		}
		_ = t.step("recovery-start", state, msg)
		err = errors.Join(err, recovery)
	}()
	if err = p.beforeUpdate(t, running); err != nil {
		return err
	}
	if err = p.runSteam(t, target); err != nil {
		return err
	}
	if err = t.step("update", "done", "SteamCMD 更新完成"); err != nil {
		return err
	}
	if err = t.run("permissions", "修复文件权限", p.fixOwnership); err != nil {
		return err
	}
	if err = t.run("start", "恢复更新前的服务状态", func() error { return p.restoreRunning(running) }); err != nil {
		return err
	}
	local := p.localManifest()
	if !local.complete() || local.id != target {
		return errors.New("更新后本地清单与目标版本不一致")
	}
	t.data["local_buildid"], t.data["local_manifest"], t.data["update_available"], t.data["repair_required"] = local.build, local.id, false, false
	return nil
}
