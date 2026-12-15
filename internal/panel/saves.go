package panel

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	slotID         = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	slotSeparators = regexp.MustCompile(`[^a-z0-9_-]+`)
	worldID        = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
	dedicatedName  = regexp.MustCompile(`(?m)^DedicatedServerName=([^\r\n]*)`)
	emptySave      = errors.New("当前存档目录为空，无法备份")
)

func (p *Panel) ensureSaves() error {
	for _, dir := range []string{p.slots, p.backups, p.imports} {
		if err := safeDir(p.saves, dir); err != nil {
			return err
		}
		if err := makedir(dir); err != nil {
			return err
		}
	}
	return nil
}

func slotData(dir string) string { return path(dir, "SaveGames", "0") }

func worlds(dir string) []string {
	entries, _ := os.ReadDir(dir)
	result := []string{}
	for _, e := range entries {
		if e.IsDir() && worldID.MatchString(e.Name()) && regular(path(dir, e.Name(), "Level.sav")) {
			result = append(result, e.Name())
		}
	}
	return result
}

// PalServer reads this section even when old panels have written a
// different DedicatedServerName in PalGameInstance or ServerSettings.
const localSettings = "[/Script/Pal.PalGameLocalSettings]"

func localWorldSection(raw []byte) (int, int) {
	offset := 0
	start := -1
	for line := range bytes.Lines(raw) {
		trimmed := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")))
		if bytes.HasPrefix(trimmed, []byte("[")) {
			if start >= 0 {
				return start, offset
			}
			if bytes.EqualFold(trimmed, []byte(localSettings)) {
				start = offset + len(line)
			}
		}
		offset += len(line)
	}
	return start, len(raw)
}

func setWorld(raw []byte, id string) []byte {
	line := []byte("DedicatedServerName=" + id)
	// Keep pre-existing legacy keys in sync for rollback to v3.
	data := dedicatedName.ReplaceAllLiteral(raw, line)
	start, end := localWorldSection(data)
	if start >= 0 && dedicatedName.Match(data[start:end]) {
		return data
	}
	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	if start < 0 {
		if len(data) > 0 && data[len(data)-1] != '\n' {
			data = append(data, eol...)
		}
		data = append(data, localSettings+eol...)
		start = len(data)
	}
	if start > 0 && data[start-1] != '\n' {
		line = append([]byte(eol), line...)
	}
	return slices.Insert(data, start, append(line, eol...)...)
}

func worldIn(data []byte) string {
	if m := dedicatedName.FindSubmatch(data); m != nil && worldID.Match(m[1]) {
		return strings.ToUpper(string(m[1]))
	}
	return ""
}

func localWorld(raw []byte) string {
	if start, end := localWorldSection(raw); start >= 0 {
		return worldIn(raw[start:end])
	}
	return ""
}

func (p *Panel) currentWorld() string {
	raw, _ := os.ReadFile(p.gameUser)
	configured := first(localWorld(raw), worldIn(raw))
	found := worlds(p.active)
	if len(found) == 0 {
		return configured
	}
	for _, id := range found {
		if strings.EqualFold(id, configured) {
			return id
		}
	}
	return found[0]
}

func (p *Panel) activeInfo() object {
	id := p.currentWorld()
	dir := path(p.active, id)
	stats, _ := scanTree(dir, "")
	return object{"world_id": strings.ToUpper(id), "path": dir, "size_bytes": stats.size, "updated_at": stats.updated(), "savegames_root": p.active}
}

// v3 metadata may carry a local offset, while new records are in UTC.
func rankTime(value string) string {
	t := parseTime(value)
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("20060102150405.000000000")
}

func (p *Panel) listSlots() ([]object, error) {
	if err := p.ensureSaves(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p.slots)
	if err != nil {
		return nil, err
	}
	active := strings.ToUpper(p.currentWorld())
	recorded := text(optional(p.activeSlot)["slot_id"])
	list := []object{}
	selected, best := "", ""
	for _, e := range entries {
		id := e.Name()
		if !e.IsDir() || !slotID.MatchString(id) {
			continue
		}
		dir := path(p.slots, id)
		meta := optional(path(dir, "metadata.json"))
		root := slotData(dir)
		if err := safeDir(p.slots, root); err != nil {
			return nil, err
		}
		world := strings.ToUpper(text(meta["world_id"]))
		if !worldID.MatchString(world) {
			world = ""
			if found := worlds(root); len(found) > 0 {
				world = strings.ToUpper(found[0])
			}
		}
		stats, err := scanTree(root, "")
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		match := world != "" && active == world
		updated := stats.updated()
		created, last := text(meta["created_at"]), text(meta["last_used_at"])
		if id == recorded && (active == "" || match) {
			selected = id
		} else if match {
			rank := strings.Join([]string{rankTime(last), rankTime(updated), rankTime(created), id}, "\x00")
			if rank > best && (recorded == "" || selected != recorded) {
				best, selected = rank, id
			}
		}
		list = append(list, object{"id": id, "name": first(text(meta["name"]), id), "world_id": world, "source": text(meta["source"]),
			"notes": text(meta["notes"]), "created_at": created, "last_used_at": meta["last_used_at"], "is_new": meta["is_new"] == true,
			"matches_active_world": match, "size_bytes": stats.size, "updated_at": updated})
	}
	for _, entry := range list {
		entry["is_active"] = entry["id"] == selected
		entry["is_same_world_copy"] = entry["matches_active_world"] == true && entry["id"] != selected
	}
	return list, nil
}

// A payload can be a world folder, its "0" parent, or a SaveGames tree.
// Uploaded ZIPs may wrap a single payload inside additional folders.
func savePayload(source string, uploaded bool) (string, []string, bool, error) {
	if regular(path(source, "Level.sav")) && worldID.MatchString(filepath.Base(source)) {
		return source, []string{filepath.Base(source)}, true, nil
	}
	for _, root := range []string{slotData(source), source} {
		if err := safeDir(source, root); err != nil {
			return "", nil, false, err
		}
		if found := worlds(root); len(found) > 0 {
			return root, found, false, nil
		}
	}
	if uploaded {
		candidates := map[string]bool{}
		err := filepath.WalkDir(source, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Name() == "Level.sav" && !d.IsDir() {
				world := filepath.Dir(name)
				if !worldID.MatchString(filepath.Base(world)) {
					return nil
				}
				parent := filepath.Dir(world)
				if filepath.Base(parent) == "0" && filepath.Base(filepath.Dir(parent)) == "SaveGames" {
					world = parent
				}
				candidates[world] = true
			}
			return nil
		})
		if err != nil {
			return "", nil, false, err
		}
		if len(candidates) > 1 {
			return "", nil, false, invalid("上传包里包含多个世界，请只上传一个存档世界")
		}
		for candidate := range candidates {
			return savePayload(candidate, false)
		}
	}
	return "", nil, false, invalid("未找到有效存档，Level.sav 需位于 32 位世界 ID 目录中")
}

func (p *Panel) populateSlot(dir, source string, uploaded bool, meta object) error {
	source = filepath.Clean(source)
	if strings.HasPrefix(source, "~/") {
		home, _ := os.UserHomeDir()
		source = path(home, source[2:])
	}
	var root string
	switch {
	case within(source, p.saved):
		root = p.saved
		running, err := p.running()
		if err != nil {
			return err
		}
		if running {
			return invalid("运行中不能从当前活跃存档目录导入，请先停服或复制到导入目录")
		}
	case within(source, p.saves):
		root = p.saves
	default:
		return invalid("只能导入存档管理目录或游戏 Saved 目录下的文件")
	}
	if err := safeDir(root, source); err != nil {
		return err
	}
	source, found, direct, err := savePayload(source, uploaded)
	if err != nil {
		return err
	}
	world := strings.ToUpper(found[0])
	dest := slotData(dir)
	if direct {
		dest = path(dest, world)
	}
	if uploaded {
		if err = makedir(filepath.Dir(dest)); err != nil {
			return err
		}
		if err = os.Rename(source, dest); err != nil {
			return err
		}
	} else {
		if _, err = scanTree(source, dest); err != nil {
			return err
		}
	}
	if !direct {
		for _, name := range found {
			upper := strings.ToUpper(name)
			if name == upper {
				continue
			}
			if exists(path(dest, upper)) {
				return invalid("存档世界目录大小写冲突")
			}
			if err = os.Rename(path(dest, name), path(dest, upper)); err != nil {
				return err
			}
		}
	}
	if !uploaded && within(source, p.saved) && exists(path(p.saved, "Config")) {
		if _, err = scanTree(path(p.saved, "Config"), path(dir, "Config")); err != nil {
			return err
		}
	}
	meta["source"], meta["source_path"], meta["world_id"] = "imported", source, world
	return nil
}

func (p *Panel) createSlot(name, id, notes, source string, uploaded bool) (object, error) {
	if name == "" {
		return nil, invalid("请输入存档名称")
	}
	if id == "" {
		id = strings.Trim(slotSeparators.ReplaceAllString(strings.ToLower(name), "-"), "-_")
		if id == "" {
			id = fmt.Sprintf("slot-%d-%s", time.Now().Unix(), randomID()[:6])
		}
		id = id[:min(len(id), 64)]
	}
	if !slotID.MatchString(id) {
		return nil, invalid("slot_id 只允许小写字母、数字、- 和 _，长度 1-64")
	}
	if err := p.ensureSaves(); err != nil {
		return nil, err
	}
	final := path(p.slots, id)
	if exists(final) {
		return nil, invalid("存档槽已存在")
	}
	dir, err := os.MkdirTemp(p.slots, ".new-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	meta := object{"id": id, "name": name, "world_id": strings.ToUpper(randomID()), "created_at": now(),
		"last_used_at": nil, "source": "new", "notes": notes, "is_new": source == ""}
	if source != "" {
		err = p.populateSlot(dir, source, uploaded, meta)
	} else {
		err = makedir(slotData(dir))
	}
	if err != nil {
		return nil, err
	}
	if err = saveJSON(path(dir, "metadata.json"), meta); err != nil {
		return nil, err
	}
	if err = os.Chmod(dir, 0755); err != nil {
		return nil, err
	}
	if err = os.Rename(dir, final); err != nil {
		return nil, err
	}
	return meta, syncDir(p.slots)
}

func (p *Panel) deleteSlot(id string) (object, error) {
	if !slotID.MatchString(id) || !directory(path(p.slots, id)) {
		return nil, invalid("存档槽不存在")
	}
	slots, err := p.listSlots()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(slots, func(s object) bool { return s["id"] == id && s["is_active"] == true }) {
		return nil, invalid("不能删除当前正在使用的存档")
	}
	dir := path(p.slots, id)
	meta := optional(path(dir, "metadata.json"))
	meta["id"] = id
	removed := path(p.slots, ".removed-"+randomID())
	if err := os.Rename(dir, removed); err != nil {
		return nil, err
	}
	return meta, os.RemoveAll(removed)
}

func (p *Panel) backup(reason string) (object, error) {
	if err := p.ensureSaves(); err != nil {
		return nil, err
	}
	if err := safeDir(p.game, p.active); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p.active)
	if os.IsNotExist(err) || (err == nil && len(entries) == 0) {
		return nil, emptySave
	}
	if err != nil {
		return nil, err
	}
	id := first(strings.ToUpper(p.currentWorld()), "unknown")
	backupID := stamp() + "-" + reason + "-" + id
	dir, err := os.MkdirTemp(p.backups, ".pending-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	stats, err := scanTree(p.active, slotData(dir))
	if err != nil {
		return nil, err
	}
	if exists(p.configDir) {
		if err := safeDir(p.game, p.configDir); err != nil {
			return nil, err
		}
		config, err := scanTree(p.configDir, path(dir, "Config", "LinuxServer"))
		if err != nil {
			return nil, err
		}
		stats.size += config.size
	}
	meta := object{"id": backupID, "world_id": id, "created_at": now(), "reason": reason, "size_bytes": stats.size}
	if err = saveJSON(path(dir, "metadata.json"), meta); err != nil {
		return nil, err
	}
	if err = os.Chmod(dir, 0755); err != nil {
		return nil, err
	}
	if err = os.Rename(dir, path(p.backups, backupID)); err != nil {
		return nil, err
	}
	return meta, syncDir(p.backups)
}

func (p *Panel) backupIfPresent(reason string) (object, error) {
	backup, err := p.backup(reason)
	if errors.Is(err, emptySave) {
		return nil, nil
	}
	return backup, err
}
