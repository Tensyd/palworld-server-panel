package panel

import (
	"net/http"
	"strings"
)

func field(data object, key string) string {
	v, _ := data[key].(string)
	return strings.TrimSpace(v)
}

func (p *Panel) saveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/saves/status", func(w http.ResponseWriter, r *http.Request) {
		if err := p.ensureSaves(); err != nil {
			fail(w, err)
			return
		}
		reply(w, 200, object{"success": true, "active": p.activeInfo(), "service": p.status(), "slot_root": p.saves, "import_hint": p.imports})
	})
	mux.HandleFunc("GET /api/saves/slots", func(w http.ResponseWriter, r *http.Request) {
		slots, err := p.listSlots()
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, 200, object{"success": true, "slots": slots})
	})
	mux.HandleFunc("POST /api/saves/backup_current", func(w http.ResponseWriter, r *http.Request) {
		details := object{}
		p.mutate(w, r, "saves.backup_current", "当前存档已备份", details, func() (object, error) {
			running, err := p.running()
			if err != nil {
				return nil, err
			}
			if running {
				return nil, conflict("服务器运行中不能手动备份，请先停服或使用切换流程自动备份")
			}
			backup, err := p.backup("manual")
			if err != nil {
				return nil, err
			}
			details["backup_id"] = backup["id"]
			return object{"backup": backup}, nil
		})
	})
	for _, action := range []string{"create_slot", "import_slot"} {
		mux.HandleFunc("POST /api/saves/"+action, func(w http.ResponseWriter, r *http.Request) {
			data, err := input(w, r)
			if err != nil {
				fail(w, err)
				return
			}
			details := object{}
			source := ""
			msg := "新存档槽已创建"
			if action == "import_slot" {
				msg = "存档已导入"
				source = field(data, "source_path")
				if source == "" {
					fail(w, invalid("请输入导入路径和存档名称"))
					return
				}
				details["source_path"] = source
			}
			p.mutate(w, r, "saves."+action, msg, details, func() (object, error) {
				slot, err := p.createSlot(field(data, "name"), field(data, "slot_id"), field(data, "notes"), source, false)
				if err != nil {
					return nil, err
				}
				details["slot_id"] = slot["id"]
				return object{"slot": slot}, nil
			})
		})
	}
	mux.HandleFunc("POST /api/saves/upload_slot", func(w http.ResponseWriter, r *http.Request) {
		upload, err := p.receiveUpload(w, r, "save")
		if err != nil {
			p.audit(clientIP(r), "saves.upload_slot", false, object{"message": err.Error()})
			fail(w, err)
			return
		}
		defer upload.close()
		details := object{"filename": upload.name}
		p.mutate(w, r, "saves.upload_slot", "存档上传并导入完成", details, func() (object, error) {
			slot, err := p.createSlot(upload.form["name"], upload.form["slot_id"], upload.form["notes"], path(upload.dir, "content"), true)
			if err != nil {
				return nil, err
			}
			details["slot_id"] = slot["id"]
			return object{"slot": slot}, nil
		})
	})
	mux.HandleFunc("POST /api/saves/switch", func(w http.ResponseWriter, r *http.Request) {
		data, err := input(w, r)
		if err != nil {
			fail(w, err)
			return
		}
		id := field(data, "slot_id")
		details := object{"slot_id": id}
		p.mutate(w, r, "saves.switch", "", details, func() (object, error) {
			result, err := p.switchSlot(id)
			if err != nil {
				return nil, err
			}
			backup, _ := result["backup"].(object)
			details["backup_id"], details["running"] = backup["id"], result["running"]
			return result, nil
		})
	})
	mux.HandleFunc("DELETE /api/saves/slots/{slot_id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("slot_id")
		p.mutate(w, r, "saves.delete_slot", "存档槽已删除", object{"slot_id": id}, func() (object, error) {
			slot, err := p.deleteSlot(id)
			return object{"slot": slot}, err
		})
	})
}
