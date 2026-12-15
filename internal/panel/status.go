package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Tensyd/palworld-server-panel/internal/gameini"
)

type playerCache struct {
	sync.Mutex
	at      time.Time
	allowed bool
	result  object
}

func (p *Panel) restJSON(route string, payload any) error {
	if !flag("PALWORLD_REST_ENABLED", false) {
		return errors.New("disabled")
	}
	password := env("PALWORLD_REST_PASSWORD", p.rcon.Password)
	if password == "" {
		return errors.New("not_configured")
	}
	address := net.JoinHostPort(env("PALWORLD_REST_HOST", "127.0.0.1"), env("PALWORLD_REST_PORT", "8212"))
	endpoint := "http://" + address + "/" + strings.TrimLeft(route, "/")
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return errors.New("request_failed")
	}
	req.SetBasicAuth(env("PALWORLD_REST_USERNAME", "admin"), password)
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: max(time.Millisecond, seconds("PALWORLD_REST_TIMEOUT_SECONDS", 5)), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("unreachable")
	}
	defer response.Body.Close()
	if response.StatusCode == 401 {
		return errors.New("auth_failed")
	}
	if response.StatusCode != 200 {
		return errors.New("request_failed")
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4<<20))
	decoder.UseNumber()
	if decoder.Decode(payload) != nil {
		return errors.New("bad_response")
	}
	return nil
}

func (p *Panel) restPlayers() ([]object, error) {
	var payload struct{ Players []any }
	if err := p.restJSON(env("PALWORLD_REST_PATH", "/v1/api/players"), &payload); err != nil {
		return nil, err
	}
	if payload.Players == nil {
		return nil, errors.New("bad_response")
	}
	result := []object{}
	for _, v := range payload.Players {
		player, ok := v.(object)
		if !ok {
			continue
		}
		result = append(result, object{"name": text(player["name"]), "account_name": text(player["accountName"]),
			"player_id": first(text(player["playerId"]), text(player["userId"])), "level": text(player["level"]), "ping": text(player["ping"])})
	}
	return result, nil
}

func parsePlayers(response string) []object {
	players := []object{}
	for line := range strings.SplitSeq(response, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), "name,") {
			continue
		}
		cols := strings.SplitN(line, ",", 3)
		if len(cols) >= 2 {
			players = append(players, object{"name": strings.TrimSpace(cols[0]), "player_id": strings.TrimSpace(cols[1]), "account_name": "", "level": "", "ping": ""})
		}
	}
	return players
}

func (p *Panel) onlinePlayers(enabled bool) object {
	cache := &p.players
	cache.Lock()
	defer cache.Unlock()
	if cache.allowed == enabled && time.Since(cache.at) < seconds("PLAYER_CACHE_TTL_SECONDS", 8) {
		return cache.result
	}
	players, err := p.restPlayers()
	source, diagnostic := "rest", ""
	if err != nil {
		players = []object{}
		source, diagnostic = "none", err.Error()
		if enabled {
			reply := p.rcon.Run("ShowPlayers", false)
			if reply.Success {
				players = parsePlayers(reply.Response)
				source, diagnostic = "rcon", ""
			} else {
				diagnostic = "rcon_failed"
			}
		}
	}
	cache.at, cache.allowed = time.Now(), enabled
	cache.result = object{"online_players": players, "players_source": source, "players_error": diagnostic,
		"players_query_ok": diagnostic == "", "players_response_empty": diagnostic == "" && len(players) == 0,
		"players_fallback_used": source == "rcon", "player_list_enabled": enabled}
	return cache.result
}

var gameVersion = regexp.MustCompile(`Game version is (v?[\d.]+)`)

type versionCache struct {
	sync.Mutex
	start, value string
	at           time.Time
}

// A startup message disappears from the log tail on busy servers. Only
// reuse a known version for the same service start, never across updates.
func (p *Panel) serverVersion(start string, rest bool) string {
	v := &p.version
	v.Lock()
	defer v.Unlock()
	if v.start == start && ((start != "" && v.value != "") || time.Since(v.at) < time.Minute) {
		return v.value
	}
	v.start, v.value, v.at = start, "", time.Now()
	if rest && strings.TrimLeft(env("PALWORLD_REST_PATH", "/v1/api/players"), "/") == "v1/api/players" {
		var response struct{ Version string }
		if p.restJSON("/v1/api/info", &response) == nil && response.Version != "" {
			v.value = response.Version
			return v.value
		}
	}
	for _, line := range p.logs(300) {
		if m := gameVersion.FindStringSubmatch(line); m != nil {
			v.value = m[1]
		}
	}
	return v.value
}

func (p *Panel) info(state object) object {
	if state["running"] != true {
		return object{"server_name": "N/A", "server_description": "", "port": "N/A", "rcon_port": "N/A", "game_version": "N/A",
			"online_players": []object{}, "players_query_ok": false, "player_list_enabled": false, "players_response_empty": false,
			"players_source": "none", "players_error": "not_running", "players_fallback_used": false, "max_players": "N/A", "exp_rate": "N/A"}
	}
	settings := map[string]string{}
	if doc, err := readSettings(p.settings); err == nil {
		settings = doc.Values
	}
	info := object{"server_name": gameini.Unquote(settings["ServerName"]), "server_description": gameini.Unquote(settings["ServerDescription"]),
		"port": first(settings["PublicPort"], "8211"), "rcon_port": first(settings["RCONPort"], env("RCON_PORT", "25575")),
		"max_players": first(settings["ServerPlayerMaxNum"], "32"), "exp_rate": first(settings["ExpRate"], "1.0")}
	for key, v := range p.onlinePlayers(settings["bShowPlayerList"] == "True") {
		info[key] = v
	}
	info["game_version"] = p.serverVersion(text(state["start_time"]), info["players_source"] == "rest")
	return info
}

func percent(used, total uint64) any {
	if total == 0 {
		return nil
	}
	return math.Round(1000*float64(min(used, total))/float64(total)) / 10
}

func cpu() (idle, total uint64) {
	buf, _ := os.ReadFile("/proc/stat")
	line, _, _ := strings.Cut(string(buf), "\n")
	fields := strings.Fields(line)
	for i, s := range fields {
		if i == 0 || i > 8 {
			continue
		}
		n, _ := strconv.ParseUint(s, 10, 64)
		total += n
		if i == 4 || i == 5 {
			idle += n
		}
	}
	return
}

func (p *Panel) systemInfo() object {
	startIdle, startTotal := cpu()
	mem := map[string]uint64{}
	raw, _ := os.ReadFile("/proc/meminfo")
	for line := range strings.SplitSeq(string(raw), "\n") {
		var key string
		var n uint64
		if _, err := fmt.Sscan(line, &key, &n); err == nil {
			mem[key] = n * 1024
		}
	}
	total := mem["MemTotal:"]
	used := total - min(total, mem["MemAvailable:"])
	var disk syscall.Statfs_t
	if syscall.Statfs(p.game, &disk) != nil {
		_ = syscall.Statfs("/", &disk)
	}
	size := uint64(disk.Bsize)
	diskUsed := (disk.Blocks - disk.Bfree) * size
	var loads [3]float64
	raw, _ = os.ReadFile("/proc/loadavg")
	fmt.Sscan(string(raw), &loads[0], &loads[1], &loads[2])
	raw, _ = os.ReadFile("/proc/uptime")
	var uptime float64
	fmt.Sscan(string(raw), &uptime)
	time.Sleep(80 * time.Millisecond)
	idle, cycles := cpu()
	var usage any
	if cycles > startTotal && idle >= startIdle {
		delta := cycles - startTotal
		usage = percent(delta-min(delta, idle-startIdle), delta)
	}
	return object{"cpu_percent": usage, "load": loads, "uptime_seconds": int64(uptime),
		"memory": object{"total": total, "used": used, "percent": percent(used, total)},
		"disk":   object{"total": disk.Blocks * size, "used": diskUsed, "free": disk.Bavail * size, "percent": percent(diskUsed, disk.Blocks*size)}}
}
