package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (p *Panel) Handler() (http.Handler, error) {
	index, err := template.ParseFS(p.assets, "templates/index.html")
	if err != nil {
		return nil, err
	}
	var page bytes.Buffer
	if err = index.Execute(&page, env("PANEL_ASSET_VERSION", strconv.FormatInt(time.Now().Unix(), 10))); err != nil {
		return nil, err
	}
	static, err := fs.Sub(p.assets, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page.Bytes())
	})
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		p.recoverPending()
		state := p.status()
		reply(w, 200, object{"status": state, "info": p.info(state),
			"upload_limits": object{"save_upload_max_bytes": p.saveLimit, "save_upload_max_extracted_bytes": p.extractionLimit, "mod_upload_max_bytes": p.modLimit}})
	})
	mux.HandleFunc("GET /api/system", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, object{"success": true, "system": p.systemInfo()})
	})
	mux.HandleFunc("GET /api/audit", func(w http.ResponseWriter, r *http.Request) {
		records := []object{}
		for _, line := range tail(p.auditFile, parameter(r, "limit")) {
			var record object
			if json.Unmarshal([]byte(line), &record) == nil && record != nil {
				records = append(records, record)
			}
		}
		slices.Reverse(records)
		reply(w, 200, object{"success": true, "records": records})
	})
	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, object{"lines": p.logs(parameter(r, "lines"))})
	})
	mux.HandleFunc("GET /api/log/stream", p.streamLogs)
	mux.HandleFunc("POST /api/rcon", p.runRCON)
	for _, action := range []string{"start", "stop", "restart"} {
		mux.HandleFunc("POST /api/"+action, func(w http.ResponseWriter, r *http.Request) {
			lock, err := p.acquire("service." + action)
			if err == nil {
				err = p.action(action)
				lock.Close()
			}
			msg := map[string]string{"start": "服务器已启动", "stop": "服务器已停止", "restart": "服务器已重启"}[action]
			if err != nil {
				msg = err.Error()
			}
			p.audit(clientIP(r), "service."+action, err == nil, object{"message": msg})
			reply(w, 200, object{"success": err == nil, "message": msg})
		})
	}
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		doc, err := p.settingsDocument()
		if err != nil {
			fail(w, err)
			return
		}
		// The Docker entrypoint rewrites these options on every start.
		// Report ownership without exposing any managed values or credentials.
		overrides := []string{}
		if p.backend == "docker" {
			overrides = append(overrides, "bShowPlayerList")
			if flag("PALWORLD_REST_ENABLED", false) {
				overrides = append(overrides, "RESTAPIEnabled", "RESTAPIPort")
			}
		}
		reply(w, 200, object{"settings": doc.Public(), "startup_overrides": overrides})
	})
	mux.HandleFunc("POST /api/config", p.saveSettings)
	mux.HandleFunc("POST /api/config/apply_restart", p.saveSettings)
	p.saveRoutes(mux)
	p.modRoutes(mux)
	p.maintenanceRoutes(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store, max-age=0")
		}
		mux.ServeHTTP(w, r)
	}), nil
}

func (p *Panel) saveSettings(w http.ResponseWriter, r *http.Request) {
	changes, err := input(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	restart := strings.HasSuffix(r.URL.Path, "/apply_restart")
	action := "config.save"
	if restart {
		action = "config.save_restart"
	}
	lock, err := p.acquire(action)
	if err != nil {
		p.audit(clientIP(r), action, false, object{"message": err.Error()})
		fail(w, err)
		return
	}
	defer lock.Close()
	values, changed, err := p.changeSettings(changes)
	details := object{"changed_keys": changed}
	if err != nil {
		details["message"] = err.Error()
		p.audit(clientIP(r), action, false, details)
		fail(w, err)
		return
	}
	body := object{"success": true, "settings": values}
	code := 200
	if restart {
		body["message"] = "配置已保存，服务器已重启"
		if err = p.action("restart"); err != nil {
			body["message"], body["success"], code = "配置已保存，重启失败："+err.Error(), false, 502
		}
		details["message"] = body["message"]
	}
	p.audit(clientIP(r), action, err == nil, details)
	reply(w, code, body)
}

func (p *Panel) runRCON(w http.ResponseWriter, r *http.Request) {
	data, err := input(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	command := strings.TrimSpace(text(data["command"]))
	if command == "" {
		fail(w, invalid("No command provided"))
		return
	}
	verb := strings.ToLower(strings.Fields(command)[0])
	if verb == "broadcast" && strings.IndexFunc(command, func(c rune) bool { return c > 127 }) >= 0 {
		msg := "Palworld RCON 广播仅可靠支持英文/ASCII 字符，中文或表情会被游戏端错误解析"
		p.audit(clientIP(r), "rcon.command", false, object{"command": command, "message": msg})
		reply(w, 400, object{"success": false, "acknowledged": false, "response": "", "message": msg})
		return
	}
	result := p.rcon.Run(command, verb == "showplayers" || verb == "broadcast")
	p.audit(clientIP(r), "rcon.command", result.Success, object{"command": command, "acknowledged": result.Acknowledged, "message": result.Message})
	code := 200
	if !result.Success {
		code = 502
	}
	reply(w, code, result)
}

// Compare adjacent windows by position, preserving repeated messages.
func newLines(previous, lines []string) []string {
	overlap := min(len(previous), len(lines))
	for overlap > 0 && !slices.Equal(previous[len(previous)-overlap:], lines[:overlap]) {
		overlap--
	}
	return lines[overlap:]
}

func (p *Panel) streamLogs(w http.ResponseWriter, r *http.Request) {
	select {
	case p.streams <- struct{}{}:
		defer func() { <-p.streams }()
	default:
		w.Header().Set("Retry-After", "30")
		reply(w, 503, object{"message": "日志流连接数已达上限，请稍后重试"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	stop := time.NewTimer(seconds("LOG_STREAM_MAX_SECONDS", 60))
	defer stop.Stop()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var previous []string
	for {
		lines := p.logs(100)
		for _, line := range newLines(previous, lines) {
			if _, err := fmt.Fprintf(w, "data: %s\n\n", strings.ReplaceAll(line, "\r", "")); err != nil {
				return
			}
		}
		previous = lines
		fmt.Fprint(w, "data: \n\n")
		if err := controller.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-stop.C:
			return
		case <-ticker.C:
		}
	}
}
