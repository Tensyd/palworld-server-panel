package panel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Keep the old live directory on the game volume until both the readiness
// probe and metadata commit succeed. Recovery replays the same rollback.
type saveOperation struct {
	Slot      string `json:"slot"`
	Running   bool   `json:"was_running"`
	HadWorlds bool   `json:"had_worlds"`
	UserINI   []byte `json:"old_ini"`
	Active    []byte `json:"old_active"`
	Metadata  []byte `json:"old_metadata"`
}

func readOptionalFile(name string) ([]byte, error) {
	data, err := os.ReadFile(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

func restoreFile(name string, original []byte) error {
	if original != nil {
		return writeFile(name, original)
	}
	err := os.Remove(name)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func finishTransaction(root string) error {
	discarded := root + ".finished-" + randomID()
	if err := os.Rename(root, discarded); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(root)); err != nil {
		return err
	}
	return os.RemoveAll(discarded)
}

func (p *Panel) undoSwitch() error {
	if err := safeDir(p.game, p.saveTxn); err != nil {
		return err
	}
	var op saveOperation
	if err := readJSON(path(p.saveTxn, "operation.json"), &op); err != nil {
		return err
	}
	if !slotID.MatchString(op.Slot) {
		return errors.New("存档切换记录无效")
	}
	if exists(path(p.saveTxn, "committed")) {
		return finishTransaction(p.saveTxn)
	}
	if exists(path(p.saveTxn, "swapping")) {
		if err := p.restoreRunning(false); err != nil {
			return err
		}
		previous := path(p.saveTxn, "previous")
		if !op.HadWorlds || directory(previous) {
			if exists(p.active) {
				if err := os.Rename(p.active, path(p.saveTxn, "rejected-"+randomID())); err != nil {
					return err
				}
			}
			if op.HadWorlds {
				if err := os.Rename(previous, p.active); err != nil {
					return err
				}
			}
		}
		if err := restoreFile(p.gameUser, op.UserINI); err != nil {
			return err
		}
		if err := restoreFile(p.activeSlot, op.Active); err != nil {
			return err
		}
		if err := restoreFile(path(p.slots, op.Slot, "metadata.json"), op.Metadata); err != nil {
			return err
		}
		if err := p.fixOwnership(); err != nil {
			return err
		}
	}
	if err := p.restoreRunning(op.Running); err != nil {
		return err
	}
	return finishTransaction(p.saveTxn)
}

func (p *Panel) switchSlot(id string) (result object, err error) {
	if !slotID.MatchString(id) || !directory(path(p.slots, id)) {
		return nil, invalid("目标存档槽不存在")
	}
	slot := path(p.slots, id)
	if err = safeDir(p.saves, slotData(slot)); err != nil {
		return nil, err
	}
	if err = safeDir(p.game, p.active); err != nil {
		return nil, err
	}
	if err = safeDir(p.game, p.configDir); err != nil {
		return nil, err
	}
	var meta object
	metaFile := path(slot, "metadata.json")
	if err = readJSON(metaFile, &meta); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if meta == nil {
		meta = object{"id": id, "name": id}
	}
	found := worlds(slotData(slot))
	world := strings.ToUpper(text(meta["world_id"]))
	if len(found) == 0 {
		if meta["is_new"] != true {
			return nil, invalid("目标存档槽无有效存档")
		}
		if world == "" {
			world = strings.ToUpper(randomID())
		}
	} else {
		if world == "" {
			world = strings.ToUpper(found[0])
		}
		if !slices.ContainsFunc(found, func(w string) bool { return strings.EqualFold(world, w) }) {
			return nil, invalid("存档槽中的世界 ID 与目录不一致")
		}
	}
	if !worldID.MatchString(world) {
		return nil, invalid("world_id 必须是 32 位十六进制字符串")
	}
	if err = makedir(p.game); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(p.game, ".save-preflight-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)
	next := path(staging, "next")
	if len(found) > 0 {
		if _, err = scanTree(slotData(slot), next); err != nil {
			return nil, err
		}
		for _, w := range found {
			if strings.EqualFold(w, world) && w != world {
				if err = os.Rename(path(next, w), path(next, world)); err != nil {
					return nil, err
				}
			}
		}
	} else if err = makedir(next); err != nil {
		return nil, err
	}
	running, err := p.running()
	if err != nil {
		return nil, err
	}
	hadRCON := running && p.docker == nil && p.rconListening()
	op := saveOperation{Slot: id, Running: running}
	if err = saveJSON(path(staging, "operation.json"), op); err != nil {
		return nil, err
	}
	if err = os.Rename(staging, p.saveTxn); err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if err == nil || committed {
			return
		}
		if recovery := p.undoSwitch(); recovery != nil {
			err = fmt.Errorf("%w；恢复失败：%v", err, recovery)
		} else {
			err = fmt.Errorf("%w；已恢复切换前状态", err)
		}
	}()
	steps := []object{}
	step := func(name, msg string) { steps = append(steps, object{"step": name, "success": true, "message": msg}) }
	if err = p.restoreRunning(false); err != nil {
		return nil, err
	}
	step("stop", "已确认游戏停止")
	backup, err := p.backupIfPresent("before-switch")
	if err != nil {
		return nil, err
	}
	step("backup", first(text(backup["id"]), "当前存档目录为空，跳过备份"))
	op.HadWorlds = exists(p.active)
	if op.UserINI, err = readOptionalFile(p.gameUser); err != nil {
		return nil, err
	}
	if op.Active, err = readOptionalFile(p.activeSlot); err != nil {
		return nil, err
	}
	if op.Metadata, err = readOptionalFile(metaFile); err != nil {
		return nil, err
	}
	if err = saveJSON(path(p.saveTxn, "operation.json"), op); err != nil {
		return nil, err
	}
	if err = makedir(filepath.Dir(p.active)); err != nil {
		return nil, err
	}
	if err = writeFile(path(p.saveTxn, "swapping"), nil); err != nil {
		return nil, err
	}
	if op.HadWorlds {
		if err = os.Rename(p.active, path(p.saveTxn, "previous")); err != nil {
			return nil, err
		}
	}
	if err = os.Rename(path(p.saveTxn, "next"), p.active); err != nil {
		return nil, err
	}
	data := setWorld(op.UserINI, world)
	if err = writeFile(p.gameUser, data); err != nil {
		return nil, err
	}
	step("switch", world)
	if err = p.fixOwnership(); err != nil {
		return nil, err
	}
	step("permissions", "权限已就绪")
	if err = p.resumeAfterSwap(running, hadRCON); err != nil {
		return nil, err
	}
	msg := "存档切换完成，服务器保持停止"
	if running {
		msg = "存档切换完成，服务器已启动"
	}
	step("start", msg)
	meta["last_used_at"], meta["world_id"] = now(), world
	if err = saveJSON(metaFile, meta); err != nil {
		return nil, err
	}
	if err = saveJSON(p.activeSlot, object{"slot_id": id, "world_id": world, "updated_at": now()}); err != nil {
		return nil, err
	}
	if err = writeFile(path(p.saveTxn, "committed"), nil); err != nil {
		return nil, err
	}
	committed = true
	if err = finishTransaction(p.saveTxn); err != nil {
		return nil, err
	}
	return object{"slot": meta, "backup": backup, "steps": steps, "running": running, "message": msg}, nil
}
