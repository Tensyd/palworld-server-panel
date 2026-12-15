package panel

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func entriesIfPresent(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return entries, err
}

// Discover the on-disk layout used before catalog.json. Listing is read-only.
// Import the authoritative files into immutable revisions on first mutation.
func (p *Panel) legacyCatalog() (*catalog, error) {
	c := &catalog{Mods: map[string]*modEntry{}, Trash: map[string]*modEntry{}, Deployed: map[string]modTarget{}}
	metadata := map[string]object{}
	files, err := entriesIfPresent(path(p.mods, "metadata"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if !f.Type().IsRegular() || filepath.Ext(f.Name()) != ".json" {
			continue
		}
		data := optional(path(p.mods, "metadata", f.Name()))
		if id := text(data["id"]); modID.MatchString(id) {
			metadata[id] = data
		}
	}
	makeEntry := func(id, kind, location string, files []string) *modEntry {
		data := metadata[id]
		if _, used := c.Mods[id]; used && location != "trash" {
			base := id[:min(65, len(id))]
			id = base + "-" + location
			if c.Mods[id] != nil {
				id = base + "-" + randomID()[:12]
			}
		}
		e := &modEntry{Legacy: location}
		e.ID, e.Type, e.Files = id, kind, files
		e.Name, e.Notes = first(text(data["name"]), id), text(data["notes"])
		e.Source = first(text(data["source"]), "discovered")
		e.Created, e.Updated = text(data["created_at"]), text(data["updated_at"])
		return e
	}
	for _, source := range []struct{ location, dir string }{{"active", p.pakDir}, {"disabled", path(p.mods, "disabled")}} {
		files, err := entriesIfPresent(source.dir)
		if err != nil {
			return nil, err
		}
		groups := map[string][]string{}
		for _, f := range files {
			if !f.Type().IsRegular() || !pakName(f.Name()) {
				continue
			}
			key := identifier(strings.TrimSuffix(f.Name(), filepath.Ext(f.Name())))
			groups[key] = append(groups[key], f.Name())
		}
		for key, names := range groups {
			kind := "sig"
			if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(filepath.Ext(n), ".pak") }) {
				kind = "pak"
			}
			e := makeEntry(key, kind, source.location, names)
			e.Enabled = source.location == "active"
			c.Mods[e.ID] = e
			if e.Enabled {
				c.Deployed[e.ID] = e.target()
			}
		}
	}
	packages, err := entriesIfPresent(p.workshop)
	if err != nil {
		return nil, err
	}
	for _, pkg := range packages {
		infoFile := path(p.workshop, pkg.Name(), "Info.json")
		if !pkg.IsDir() || !regular(infoFile) {
			continue
		}
		info := optional(infoFile)
		e := makeEntry(identifier(pkg.Name()), "official", "official", []string{})
		e.Subdir = pkg.Name()
		e.Package = first(text(info["PackageName"]), pkg.Name())
		e.Version = text(info["Version"])
		if server, ok := info["IsServer"].(bool); ok {
			e.IsServer = &server
		}
		c.Mods[e.ID] = e
	}
	for id, old := range metadata {
		dir := text(old["trash_path"])
		if text(old["deleted_at"]) == "" || filepath.Dir(dir) != path(p.mods, "trash") || !directory(dir) {
			continue
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		names := []string{}
		for _, f := range files {
			if f.Type().IsRegular() && pakName(f.Name()) {
				names = append(names, f.Name())
			}
		}
		e := makeEntry(id, first(text(old["type"]), "pak"), "trash", names)
		e.Subdir, e.Deleted = filepath.Base(dir), text(old["deleted_at"])
		e.TrashID = identifier("legacy-" + e.Subdir)
		e.Package, e.Version = text(old["package_name"]), text(old["version"])
		c.Trash[e.TrashID] = e
	}
	return c, nil
}

func (p *Panel) adopt(c *catalog, e *modEntry) error {
	if e.Revision != "" {
		return nil
	}
	dir, err := p.modFiles(e)
	if err != nil {
		return err
	}
	newID := randomID()
	target := path(p.mods, "packages", newID)
	if err = safeDir(p.mods, target); err != nil {
		return err
	}
	if err = makedir(target); err != nil {
		return err
	}
	if e.Type == "official" {
		_, err = scanTree(dir, target)
	} else {
		for _, file := range e.Files {
			if err = copyFile(path(dir, file), path(target, file)); err != nil {
				break
			}
		}
	}
	if err != nil {
		os.RemoveAll(target)
		return err
	}
	if installed, ok := c.Deployed[e.ID]; ok && installed.Revision == e.Legacy && slices.Equal(installed.Files, e.Files) {
		installed.Revision = newID
		c.Deployed[e.ID] = installed
	}
	e.Revision, e.Legacy, e.Subdir = newID, "", ""
	return nil
}
