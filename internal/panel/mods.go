package panel

import (
	"os"
	"slices"
	"strings"
)

func (p *Panel) modListing(c *catalog) object {
	pending := p.pending(c)
	mods, trash := []modView{}, []modView{}
	for _, e := range c.Mods {
		mods = append(mods, p.describe(e, c, pending))
	}
	for _, e := range c.Trash {
		trash = append(trash, p.describe(e, c, pending))
	}
	slices.SortFunc(mods, func(a, b modView) int {
		if a.Enabled != b.Enabled {
			if a.Enabled {
				return -1
			}
			return 1
		}
		if order := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	slices.SortFunc(trash, func(a, b modView) int { return strings.Compare(b.Deleted, a.Deleted) })
	return object{"success": true, "mods": mods, "trash": trash}
}

func (p *Panel) addPackage(c *catalog, u *upload) (*modEntry, error) {
	entry := modEntry{modMetadata: u.parsed}
	if entry.Type != "pak" && entry.Type != "official" {
		return nil, invalid("MOD 类型无效")
	}
	entry.ID = identifier(first(entry.Package, entry.DefaultName))
	entry.Name = first(u.form["name"], entry.DefaultName)
	entry.Notes = u.form["notes"]
	entry.Source = first(entry.Source, "uploaded")
	entry.Created, entry.Updated = now(), now()
	if id := u.form["replace_id"]; id != "" {
		prev := c.Mods[id]
		if prev == nil {
			return nil, invalid("未找到指定 MOD")
		}
		if prev.Legacy == "official" {
			return nil, invalid("请先应用变更，把旧版 Workshop 包迁出游戏目录")
		}
		convert := prev.Type == "official" && entry.Source == "workshop-zip"
		if prev.Type != entry.Type && prev.Type != "sig" && !convert {
			return nil, invalid("更新包的类型必须与现有 MOD 一致")
		}
		if prev.Package != "" && prev.Package != entry.Package {
			return nil, invalid("更新包的 PackageName 与现有 MOD 不一致")
		}
		entry.ID, entry.Enabled = id, prev.Enabled
		entry.Name = first(u.form["name"], prev.Name, entry.DefaultName)
		entry.Created = first(prev.Created, entry.Created)
	} else if c.Mods[entry.ID] != nil {
		return nil, invalid("已存在相同标识的 MOD，请使用更新文件")
	}
	entry.Revision = randomID()
	packages := path(p.mods, "packages")
	if err := safeDir(p.mods, packages); err != nil {
		return nil, err
	}
	if err := makedir(packages); err != nil {
		return nil, err
	}
	dest := path(packages, entry.Revision)
	if err := os.Rename(path(u.dir, "content"), dest); err != nil {
		return nil, err
	}
	if err := syncDir(packages); err != nil {
		return nil, err
	}
	c.Mods[entry.ID] = &entry
	return &entry, nil
}

func (p *Panel) changeMod(c *catalog, action, id string) (*modEntry, error) {
	if action == "restore" {
		entry := c.Trash[id]
		if entry == nil {
			return nil, invalid("废纸篓中没有这个 MOD")
		}
		if c.Mods[entry.ID] != nil {
			return nil, invalid("MOD 库中已有相同标识，请先处理现有版本")
		}
		if entry.Legacy != "official" {
			if err := p.adopt(c, entry); err != nil {
				return nil, err
			}
		}
		entry.Enabled, entry.Updated, entry.TrashID, entry.Deleted = false, now(), "", ""
		c.Mods[entry.ID] = entry
		delete(c.Trash, id)
		return entry, nil
	}
	e := c.Mods[id]
	if e == nil {
		return nil, invalid("未找到指定 MOD")
	}
	if action == "enable" && e.Type != "pak" {
		return nil, invalid("此包不能在 Linux Palworld 服务端部署")
	}
	if e.Legacy != "official" {
		if err := p.adopt(c, e); err != nil {
			return nil, err
		}
	}
	e.Enabled, e.Updated = action == "enable", now()
	if action == "delete" {
		e.Deleted, e.TrashID = now(), randomID()
		c.Trash[e.TrashID] = e
		delete(c.Mods, id)
	}
	return e, nil
}

func (p *Panel) cleanPackages(c *catalog) error {
	referenced := map[string]bool{}
	for _, group := range []map[string]*modEntry{c.Mods, c.Trash} {
		for _, e := range group {
			referenced[e.Revision] = true
		}
	}
	for _, target := range c.Deployed {
		referenced[target.Revision] = true
	}
	root := path(p.mods, "packages")
	if err := safeDir(p.mods, root); err != nil {
		return err
	}
	dirs, err := entriesIfPresent(root)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !referenced[dir.Name()] && revisionID.MatchString(dir.Name()) {
			if err = os.RemoveAll(path(root, dir.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Panel) emptyTrash(c *catalog) (object, error) {
	for _, e := range c.Trash {
		if e.Legacy == "official" {
			return nil, invalid("请先应用变更，把旧版 Workshop 包迁出游戏目录")
		}
	}
	count := len(c.Trash)
	c.Trash = map[string]*modEntry{}
	if err := saveJSON(p.catalog, c); err != nil {
		return nil, err
	}
	if err := p.cleanPackages(c); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(path(p.mods, "trash")); err != nil {
		return nil, err
	}
	return object{"count": count}, nil
}
