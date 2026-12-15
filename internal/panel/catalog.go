package panel

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type modMetadata struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	DefaultName  string          `json:"default_name,omitempty"`
	Notes        string          `json:"notes"`
	Source       string          `json:"source"`
	Type         string          `json:"type"`
	Enabled      bool            `json:"enabled"`
	Files        []string        `json:"file_names"`
	Created      string          `json:"created_at"`
	Updated      string          `json:"updated_at"`
	TrashID      string          `json:"trash_id,omitempty"`
	Deleted      string          `json:"deleted_at,omitempty"`
	Package      string          `json:"package_name,omitempty"`
	Version      string          `json:"version,omitempty"`
	IsServer     *bool           `json:"is_server,omitempty"`
	Rules        json.RawMessage `json:"install_rules,omitempty"`
	Dependencies json.RawMessage `json:"dependencies,omitempty"`
	Reason       string          `json:"archive_reason,omitempty"`
	Size         int64           `json:"size_bytes,omitempty"`
}

type modEntry struct {
	modMetadata
	Revision string `json:"revision,omitempty"`
	Legacy   string `json:"legacy,omitempty"`
	Subdir   string `json:"subdir,omitempty"`
}

type modTarget struct {
	Revision string   `json:"revision"`
	Files    []string `json:"files"`
}

type catalog struct {
	Mods          map[string]*modEntry `json:"mods"`
	Trash         map[string]*modEntry `json:"trash"`
	Deployed      map[string]modTarget `json:"deployed"`
	Applied       string               `json:"applied_at,omitempty"`
	LastOperation string               `json:"last_operation,omitempty"`
}

var modID = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,79}$`)
var revisionID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var modSeparators = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func identifier(name string) string {
	id := strings.ToLower(strings.Trim(modSeparators.ReplaceAllString(name, "-"), "._-"))
	if id == "" {
		return fmt.Sprintf("mod-%x", sha256.Sum256([]byte(name)))[:16]
	}
	return id[:min(80, len(id))]
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, "\\\x00")
}
func pakName(name string) bool {
	return validName(name) && slices.Contains([]string{".pak", ".sig", ".utoc", ".ucas"}, strings.ToLower(filepath.Ext(name)))
}

func (p *Panel) packageDir(entry *modEntry) (string, error) {
	if !modID.MatchString(entry.ID) {
		return "", invalid("MOD 标识无效")
	}
	if entry.Revision != "" {
		if !revisionID.MatchString(entry.Revision) {
			return "", invalid("MOD 文件版本无效")
		}
		dir := path(p.mods, "packages", entry.Revision)
		return dir, safeDir(p.mods, dir)
	}
	base := map[string]string{"active": p.pakDir, "disabled": path(p.mods, "disabled"), "official": p.workshop, "trash": path(p.mods, "trash")}[entry.Legacy]
	if base == "" {
		return "", invalid("旧版 MOD 目录无效")
	}
	dir := base
	if entry.Subdir != "" {
		if !validName(entry.Subdir) {
			return "", invalid("旧版 MOD 子目录无效")
		}
		dir = path(dir, entry.Subdir)
	}
	if entry.Legacy == "trash" && entry.Type == "official" {
		dir = path(dir, entry.ID)
	}
	root := p.mods
	if entry.Legacy == "active" || entry.Legacy == "official" {
		root = p.game
	}
	return dir, safeDir(root, dir)
}

func (p *Panel) modFiles(entry *modEntry) (string, error) {
	dir, err := p.packageDir(entry)
	if err != nil {
		return "", err
	}
	for _, name := range entry.Files {
		if !pakName(name) || !regular(path(dir, name)) {
			return "", invalid("找不到有效的 MOD 文件：" + name)
		}
	}
	return dir, nil
}

func (p *Panel) loadCatalog() (*catalog, error) {
	var c catalog
	err := readJSON(p.catalog, &c)
	if os.IsNotExist(err) {
		return p.legacyCatalog()
	}
	if err != nil {
		return nil, err
	}
	if c.Mods == nil || c.Trash == nil || c.Deployed == nil {
		return nil, errors.New("MOD 库索引不完整")
	}
	for _, group := range []map[string]*modEntry{c.Mods, c.Trash} {
		for key, e := range group {
			if e == nil || !modID.MatchString(e.ID) || !modID.MatchString(key) {
				return nil, errors.New("MOD 库中的标识无效")
			}
		}
	}
	for _, item := range c.Deployed {
		for _, name := range item.Files {
			if !pakName(name) {
				return nil, errors.New("MOD 部署文件名无效")
			}
		}
	}
	return &c, nil
}

func (e *modEntry) target() modTarget {
	names := slices.Clone(e.Files)
	slices.Sort(names)
	return modTarget{first(e.Revision, e.Legacy), names}
}

func (c *catalog) desired() map[string]modTarget {
	result := map[string]modTarget{}
	for key, e := range c.Mods {
		if e.Enabled && (e.Type == "pak" || e.Type == "sig") {
			result[key] = e.target()
		}
	}
	return result
}

func (p *Panel) pending(c *catalog) map[string]bool {
	desired := c.desired()
	result := map[string]bool{}
	for id, want := range desired {
		if current, ok := c.Deployed[id]; !ok || want.Revision != current.Revision || !slices.Equal(want.Files, current.Files) {
			result[id] = true
		}
	}
	for id, item := range c.Deployed {
		if _, ok := desired[id]; !ok {
			result[id] = true
			continue
		}
		for _, name := range item.Files {
			actual, err := os.Lstat(path(p.pakDir, name))
			if err != nil || !actual.Mode().IsRegular() {
				result[id] = true
				break
			}
			if revisionID.MatchString(item.Revision) {
				want, err := os.Lstat(path(p.mods, "packages", item.Revision, name))
				if err != nil || actual.Size() != want.Size() || !actual.ModTime().Equal(want.ModTime()) {
					result[id] = true
					break
				}
			}
		}
	}
	for _, group := range []map[string]*modEntry{c.Mods, c.Trash} {
		for _, e := range group {
			if e.Legacy == "official" {
				result[e.ID] = true
			}
		}
	}
	return result
}

type modView struct {
	modMetadata
	FileInfo      []object `json:"files"`
	Bytes         int64    `json:"size_bytes"`
	Deployed      bool     `json:"deployed"`
	Pending       bool     `json:"needs_restart"`
	CanEnable     bool     `json:"can_enable"`
	Compatibility string   `json:"compatibility"`
}

func (p *Panel) describe(e *modEntry, c *catalog, pending map[string]bool) modView {
	result := modView{modMetadata: e.modMetadata, FileInfo: []object{}, Pending: pending[e.ID]}
	_, result.Deployed = c.Deployed[e.ID]
	dir, err := p.modFiles(e)
	if err == nil {
		for _, name := range e.Files {
			file := path(dir, name)
			info, statErr := os.Lstat(file)
			if statErr != nil {
				err = statErr
				break
			}
			result.Bytes += info.Size()
			result.FileInfo = append(result.FileInfo, object{"name": name, "path": file, "size_bytes": info.Size(), "updated_at": info.ModTime().UTC().Format(time.RFC3339)})
		}
	}
	if result.Bytes == 0 {
		result.Bytes = e.Size
	}
	result.CanEnable = e.Type == "pak" && err == nil
	switch {
	case err != nil:
		result.Compatibility = err.Error()
	case e.Type == "official":
		result.Compatibility = first(e.Reason, "官方 Workshop 包已归档。") + " 此包需使用相应加载器。"
	case e.Source == "workshop-zip":
		result.Compatibility = "已提取清单声明的服务端 PAK。客户端要求以 MOD 作者说明为准。"
	case e.Type == "sig":
		result.Compatibility = "单独的签名文件无法加载。请上传包含同名 PAK 和 SIG 的 ZIP。"
	default:
		result.Compatibility = "请使用 MOD 作者提供的服务端版本。部分 PAK 也要求玩家安装同一版本。"
	}
	return result
}
