package panel

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	must(t, err)
	return string(data)
}

func script(t *testing.T, name, body string) {
	t.Helper()
	must(t, writeFile(name, []byte("#!/bin/sh\nset -eu\n"+body+"\n")))
	must(t, os.Chmod(name, 0755))
}

// Never use the host's game, service manager, Steam endpoint or panel data.
func testPanel(t *testing.T) *Panel {
	t.Helper()
	dir := t.TempDir()
	for _, setting := range os.Environ() {
		name, _, _ := strings.Cut(setting, "=")
		for _, prefix := range []string{"PALWORLD_", "PANEL_", "STEAMCMD", "MOD_", "SAVE_", "RCON_", "AUTO_UPDATE_", "LOG_STREAM_"} {
			if strings.HasPrefix(name, prefix) && name != "PANEL_FILES_BIN" {
				t.Setenv(name, "")
				break
			}
		}
	}
	for _, key := range []string{"CONFIG_BACKUP_DIR", "DEFAULT_PALWORLD_SETTINGS", "AUDIT_LOG", "PLAYER_CACHE_TTL_SECONDS"} {
		t.Setenv(key, "")
	}
	t.Setenv("PANEL_HOME", dir)
	t.Setenv("PANEL_USER", "testpanel")
	t.Setenv("PANEL_ENV_FILE", path(dir, "test.env"))
	t.Setenv("PANEL_SERVICE_TIMEOUT_SECONDS", "0")
	t.Setenv("STEAM_MANIFEST_URL", "http://127.0.0.1:1")
	t.Setenv("MANIFEST_RETRIES", "1")
	t.Setenv("RCON_PASSWORD", "local-test")
	t.Setenv("RCON_PORT", "1")
	t.Setenv("RCON_TIMEOUT_SECONDS", "0.01")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("JOURNALCTL", "/bin/false")
	t.Setenv("CHOWN", "/bin/true")
	t.Setenv("SYSTEMCTL", path(dir, "systemctl"))
	script(t, path(dir, "sudo"), `test "$1" = -n
shift
exec "$@"`)
	script(t, path(dir, "systemctl"), `
case "$1" in
 is-active) if [ -e "$PANEL_HOME/$2" ]; then cat "$PANEL_HOME/$2"; else echo inactive; exit 3; fi ;;
 start|restart) echo active > "$PANEL_HOME/$2" ;;
 stop) echo inactive > "$PANEL_HOME/$2" ;;
 --no-block) echo "$*" > "$PANEL_HOME/queued" ;;
 show) echo MainPID=101 ;;
 *) exit 1 ;;
esac`)
	p := New(os.DirFS("../.."))
	t.Cleanup(p.jobs.Wait)
	return p
}

func TestOperationExclusionAndStaleJobs(t *testing.T) {
	p := testPanel(t)
	lock, err := p.acquire("update")
	must(t, err)
	defer lock.Close()
	file := path(p.saves, ".operation.lock")
	first := contents(t, file)
	if next, err := p.acquire("install"); !errors.Is(err, errBusy) {
		if next != nil {
			next.Close()
		}
		t.Fatalf("got %v, want busy", err)
	}
	if contents(t, file) != first {
		t.Fatal("contending worker replaced the owner's metadata")
	}
	old := object{"running": true, "started_at": "2020-05-01T01:02:03+0800"}
	must(t, saveJSON(p.updateFile, old))
	if p.updateStatus()["running"] != true {
		t.Fatal("reclaimed live worker")
	}
	must(t, lock.Close())
	must(t, writeFile(path(p.home, p.autoService), []byte("activating")))
	if p.updateStatus()["running"] != true {
		t.Fatal("reclaimed activating unit")
	}
	must(t, os.Remove(path(p.home, p.autoService)))
	if state := p.updateStatus(); state["phase"] != "failed" || state["running"] != false {
		t.Fatal(state)
	}
	must(t, saveJSON(p.updateFile, object{"running": true, "started_at": now()}))
	if p.updateStatus()["running"] != true {
		t.Fatal("reclaimed a new job")
	}
	for _, state := range []string{"activating", "deactivating", "reloading", "unknown", ""} {
		must(t, writeFile(path(p.home, p.gameService), []byte(state)))
		if _, err = p.running(); err == nil {
			t.Fatalf("accepted uncertain service state %q", state)
		}
	}
}

func TestInstallFilesAndManagedConfig(t *testing.T) {
	p := testPanel(t)
	for _, key := range strings.Fields("PANEL_PORT PANEL_DIR PANEL_ROOT_EXEC_DIR PALWORLD_DIR PALWORLD_SERVICE PALWORLD_BACKEND RCON_HOST PALWORLD_APP_ID PALWORLD_DEPOT_ID STEAMCMD AUTO_UPDATE_ENABLED MOD_LIBRARY_ROOT MOD_UPLOAD_MAX_BYTES PALWORLD_MOD_MODE PANEL_ASSET_VERSION") {
		t.Setenv(key, "")
	}
	p.envFile = path(t.TempDir(), "settings")
	must(t, writeFile(p.envFile, []byte("RCON_PASSWORD=\"old secret\""+"\nPANEL_PORT=9001\n")))
	t.Setenv("PANEL_ENV_FILE", p.envFile)
	t.Setenv("PANEL_UPDATE_SERVICE", "custom-update.service")
	t.Setenv("PALWORLD_QUERY_PORT", "27999")
	must(t, p.prepareEnvironment())
	p = New(p.assets)
	units, err := p.units()
	must(t, err)
	for name, want := range map[string]string{p.panelService: "User=testpanel", p.installService: p.execDir + "/panel install --service", p.updateService: "panel update --apply", p.autoService: "panel update --auto", p.timer: "Unit=" + p.autoService, "palworld-panel.sudoers": "--no-block start custom-update.service"} {
		if !strings.Contains(units[name], want) {
			t.Fatalf("%s missing %q", name, want)
		}
	}
	t.Setenv("SERVER_NAME", "Private test")
	t.Setenv("SERVER_MAX_PLAYERS", "4")
	t.Setenv("SERVER_DESCRIPTION", "Local")
	must(t, writeFile(p.defaults, []byte("OptionSettings=(ServerName=\"Default Palworld Server\",ServerDescription=\"\",ServerPlayerMaxNum=32)")))
	must(t, p.ConfigureGame(true))
	seeded, err := readSettings(p.settings)
	must(t, err)
	if seeded.Values["ServerName"] != "\"Private test\"" || seeded.Values["ServerDescription"] != "\"Local\"" || seeded.Values["ServerPlayerMaxNum"] != "4" || localWorld([]byte(contents(t, p.gameUser))) == "" {
		t.Fatal("fresh install did not use the deployment settings")
	}
	original := `OptionSettings=(ServerName="原服",ServerDescription="RCONPort=0, (1)",AdminPassword="bad",RCONPort=0)`
	must(t, writeFile(p.settings, []byte(original)))
	must(t, p.ConfigureGame(true))
	cfg := contents(t, p.settings)
	for _, v := range []string{`ServerName="原服"`, `ServerDescription="RCONPort=0, (1)"`, `AdminPassword="old secret"`, "QueryPort=27999"} {
		if !strings.Contains(cfg, v) {
			t.Fatalf("%s absent from %s", v, cfg)
		}
	}
	if values, _, err := p.changeSettings(object{"ExpRate": 2.0}); err != nil || values["AdminPassword"] != "" {
		t.Fatal(values, err)
	}
	backups, err := os.ReadDir(p.configBackups)
	must(t, err)
	if len(backups) != 1 || contents(t, path(p.configBackups, backups[0].Name())) != cfg {
		t.Fatal("missing configuration backup")
	}
	p.execDir = path(p.data, "bin")
	if _, err := p.units(); err == nil {
		t.Fatal("accepted privileged program in the data tree")
	}
}

func TestPlayerPolicyAndREST(t *testing.T) {
	p := testPanel(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "admin" || password != "local-test" {
			http.Error(w, "denied", 401)
			return
		}
		switch r.URL.Path {
		case "/v1/api/info":
			io.WriteString(w, `{"version":"v1.0.5.102999"}`)
		case "/v1/api/players":
			io.WriteString(w, `{"players":[{"name":"玩家","userId":999999999999999999,"accountName":"player","level":4,"ping":12}]}`)
		case "/empty":
			io.WriteString(w, `{"players":[]}`)
		default:
			http.Error(w, "offline", 503)
		}
	}))
	defer server.Close()
	addr := server.Listener.Addr().(*net.TCPAddr)
	_, port, err := net.SplitHostPort(addr.String())
	must(t, err)
	t.Setenv("PALWORLD_REST_ENABLED", "true")
	t.Setenv("PALWORLD_REST_PORT", port)
	result := p.onlinePlayers(false)
	players := result["online_players"].([]object)
	if result["players_source"] != "rest" || len(players) != 1 || players[0]["player_id"] != "999999999999999999" || players[0]["level"] != "4" {
		t.Fatal(result)
	}
	if version := p.serverVersion("start-1", true); version != "v1.0.5.102999" {
		t.Fatal(version)
	}
	t.Setenv("PALWORLD_REST_PATH", "/empty")
	if next := p.onlinePlayers(true); next["players_response_empty"] != true || next["players_fallback_used"] != false {
		t.Fatal(next)
	}
	t.Setenv("PALWORLD_REST_PATH", "/offline")
	if next := p.onlinePlayers(false); next["players_error"] != "request_failed" || next["players_source"] != "none" {
		t.Fatal(next)
	}
}

func TestBoundedTailAndLogOverlap(t *testing.T) {
	name := filepath.Join(t.TempDir(), "audit")
	must(t, writeFile(name, []byte(strings.Repeat("abc", 100000)+"\na\nb\na\n")))
	if got := tail(name, 80); !slices.Equal(got, []string{"a", "b", "a"}) {
		t.Fatal("incorrect log window")
	}
	if got := newLines([]string{"a", "b", "a"}, []string{"b", "a", "a", "b"}); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatal(got)
	}
	if parseTime("2026-11-30T20:40:00+0800").UTC().Format(time.RFC3339) != "2026-11-30T12:40:00Z" {
		t.Fatal("legacy timestamp")
	}
}
