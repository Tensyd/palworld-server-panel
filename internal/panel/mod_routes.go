package panel

import (
	"net/http"
	"path/filepath"
)

func (p *Panel) modStatus(c *catalog) object {
	pending := p.pending(c)
	enabled := 0
	for _, e := range c.Mods {
		if e.Enabled {
			enabled++
		}
	}
	return object{
		"backend": p.backend, "mode": env("PALWORLD_MOD_MODE", "pak-safe"),
		"installed": regular(path(p.game, "PalServer.sh")), "server_running": p.status()["running"],
		"mod_library_root": p.mods, "pak_enabled_dir": p.pakDir, "official_mod_dir": filepath.Dir(p.workshop),
		"official_server_mods_supported": false, "ue4ss_supported": false,
		"needs_restart": len(pending) > 0 || exists(p.modTxn), "pending_count": len(pending),
		"mods_count": len(c.Mods), "trash_count": len(c.Trash), "enabled_count": enabled,
		"job": optional(p.job), "warning": "PAK 可部署到当前服务端。仅含服务端 PAK 的 Workshop 包可提取部署，其余可归档。",
	}
}

func (p *Panel) modRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/mods/status", func(w http.ResponseWriter, r *http.Request) {
		p.recoverPending()
		c, err := p.loadCatalog()
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, 200, object{"success": true, "status": p.modStatus(c)})
	})
	mux.HandleFunc("GET /api/mods/list", func(w http.ResponseWriter, r *http.Request) {
		c, err := p.loadCatalog()
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, 200, p.modListing(c))
	})
	mux.HandleFunc("POST /api/mods/apply_restart", func(w http.ResponseWriter, r *http.Request) {
		job, err := p.launchDeployment(clientIP(r))
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, 202, object{"success": true, "message": job.Message, "job": job})
	})
	mux.HandleFunc("POST /api/mods/upload", func(w http.ResponseWriter, r *http.Request) {
		u, err := p.receiveUpload(w, r, "mod")
		if err != nil {
			p.audit(clientIP(r), "mods.upload", false, object{"message": err.Error()})
			fail(w, err)
			return
		}
		defer u.close()
		action, msg := "upload", "MOD 已导入，默认禁用"
		if u.form["replace_id"] != "" {
			action, msg = "replace", "MOD 文件已更新"
		}
		details := object{"filename": u.name}
		p.mutate(w, r, "mods."+action, msg, details, func() (object, error) {
			c, err := p.loadCatalog()
			if err != nil {
				return nil, err
			}
			entry, err := p.addPackage(c, u)
			if err != nil {
				return nil, err
			}
			details["mod_id"] = entry.ID
			return p.saveMod(c, entry)
		})
	})
	mux.HandleFunc("POST /api/mods/empty_trash", func(w http.ResponseWriter, r *http.Request) {
		p.mutate(w, r, "mods.empty_trash", "MOD 废纸篓已清理", object{}, func() (object, error) {
			c, err := p.loadCatalog()
			if err != nil {
				return nil, err
			}
			return p.emptyTrash(c)
		})
	})
	for action, message := range map[string]string{
		"enable": "已标记启用，请应用变更", "disable": "已标记禁用，请应用变更",
		"delete": "MOD 已移入废纸篓", "restore": "MOD 已恢复到库中，当前为禁用状态",
	} {
		pattern := "POST /api/mods/" + action
		if action == "delete" {
			pattern = "DELETE /api/mods/{mod_id}"
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("mod_id")
			key := "mod_id"
			if action != "delete" {
				data, err := input(w, r)
				if err != nil {
					fail(w, err)
					return
				}
				if action == "restore" {
					key = "trash_id"
				}
				id = field(data, key)
			}
			p.mutate(w, r, "mods."+action, message, object{key: id}, func() (object, error) {
				c, err := p.loadCatalog()
				if err != nil {
					return nil, err
				}
				entry, err := p.changeMod(c, action, id)
				if err != nil {
					return nil, err
				}
				return p.saveMod(c, entry)
			})
		})
	}
}

func (p *Panel) saveMod(c *catalog, e *modEntry) (object, error) {
	if err := saveJSON(p.catalog, c); err != nil {
		return nil, err
	}
	return object{"mod": p.describe(e, c, p.pending(c))}, nil
}
