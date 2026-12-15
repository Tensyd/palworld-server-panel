package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

type manifest struct{ build, id, flags string }

func (m manifest) complete() bool { return m.id != "" && m.flags == "4" }

func (p *Panel) localManifest() manifest {
	raw, _ := os.ReadFile(p.manifest)
	capture := func(pattern string) string {
		if match := regexp.MustCompile(pattern).FindSubmatch(raw); match != nil {
			return string(match[1])
		}
		return ""
	}
	return manifest{capture(`"buildid"\s+"([^"]+)"`),
		capture(`"` + regexp.QuoteMeta(p.depotID) + `"\s*\{[^}]*?"manifest"\s+"([^"]+)"`),
		capture(`"StateFlags"\s+"([^"]+)"`)}
}

func (p *Panel) fetchManifest(client *http.Client, req *http.Request) (string, error) {
	response, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return "", fmt.Errorf("Steam API %s", response.Status)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 16<<20))
	decoder.UseNumber()
	var value any
	if err = decoder.Decode(&value); err != nil {
		return "", err
	}
	for _, key := range []string{"data", p.appID, "depots", p.depotID, "manifests", "public", "gid"} {
		entry, _ := value.(object)
		value = entry[key]
	}
	switch value.(type) {
	case json.Number, string:
		if text(value) != "" {
			return text(value), nil
		}
	}
	return "", errors.New("Steam API 返回的 public manifest 为空")
}

func (p *Panel) latestManifest() (string, error) {
	endpoint := strings.ReplaceAll(env("STEAM_MANIFEST_URL", "https://api.steamcmd.net/v1/info/{app}"), "{app}", p.appID)
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "palworld-panel-updater/1.0")
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.Proxy = nil
	defer direct.CloseIdleConnections()
	clients := []*http.Client{}
	if proxy, _ := http.ProxyFromEnvironment(req); proxy != nil {
		clients = append(clients, &http.Client{Timeout: 30 * time.Second})
	}
	clients = append(clients, &http.Client{Timeout: 30 * time.Second, Transport: direct})
	attempts := max(1, integer("MANIFEST_RETRIES", 3))
	for attempt := 1; attempt <= attempts; attempt++ {
		for _, client := range clients {
			var id string
			if id, err = p.fetchManifest(client, req); err == nil {
				return id, nil
			}
		}
		if attempt < attempts {
			_ = appendLine(p.updateLog, fmt.Sprintf("%s Steam manifest %d/%d: %v", now(), attempt, attempts, err))
			time.Sleep(time.Duration(attempt) * seconds("MANIFEST_RETRY_DELAY", 5))
		}
	}
	return "", fmt.Errorf("无法获取 Steam 最新 manifest（已尝试 %d 次）：%w", attempts, err)
}

func (p *Panel) detect(t *task) error {
	t.data["backend"] = p.backend
	t.data["warn_minutes"] = integer("AUTO_UPDATE_WARN_MINUTES", 10)
	t.data["auto_update_enabled"] = p.docker == nil && flag("AUTO_UPDATE_ENABLED", false)
	if err := t.step("detect", "active", "正在核对本地和最新版本"); err != nil {
		return err
	}
	local := p.localManifest()
	latest, err := p.latestManifest()
	t.data["checked_at"] = now()
	if err != nil {
		_ = t.step("detect", "error", err.Error())
		return err
	}
	installed := regular(path(p.game, "PalServer.sh")) || regular(p.manifest) || regular(path(p.game, "Pal", "Binaries", "Linux", "PalServer-Linux-Shipping"))
	repair := installed && !local.complete()
	available := repair || (local.id != "" && latest != local.id)
	msg := "已是最新版本"
	switch {
	case repair:
		msg = "本地 manifest 缺失或损坏，需要重新校验安装"
	case local.id == "":
		msg = "无法读取本地 appmanifest，服务端可能尚未安装"
	case available:
		msg = "检测到新版本"
	}
	t.data["local_buildid"], t.data["local_manifest"], t.data["latest_manifest"] = local.build, local.id, latest
	t.data["update_available"], t.data["repair_required"] = available, repair
	return t.step("detect", "done", msg)
}
