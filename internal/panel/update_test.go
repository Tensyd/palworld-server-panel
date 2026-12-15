package panel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSteamRetryAndScheduledDetection(t *testing.T) {
	p := testPanel(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "retry", 503)
			return
		}
		io.WriteString(w, `{"data":{"2394010":{"depots":{"2394012":{"manifests":{"public":{"gid":18446744073709551614}}}}}}}`)
	}))
	defer server.Close()
	t.Setenv("STEAM_MANIFEST_URL", server.URL)
	t.Setenv("MANIFEST_RETRIES", "2")
	t.Setenv("MANIFEST_RETRY_DELAY", "0")
	t.Setenv("STEAMCMD_RETRIES", "2")
	t.Setenv("STEAMCMD_RETRY_DELAY", "0")
	must(t, writeFile(path(p.game, "PalServer.sh"), []byte("game")))
	if _, err := p.update("auto"); err != nil {
		t.Fatal(err)
	}
	status := p.updateStatus()
	if status["repair_required"] != true || status["auto_update_enabled"] != false || status["latest_manifest"] != "18446744073709551614" || status["phase"] != "checked" {
		t.Fatal(status)
	}
	must(t, writeFile(p.manifest, []byte(`"StateFlags" "6" "2394012" { "manifest" "18446744073709551614" }`)))
	script(t, p.steamcmd, `test "$1" = "-tcp"
if test "$*" = "-tcp +login anonymous +app_info_update 1 +quit"; then
    touch "$PANEL_HOME/refreshed"
    exit 0
fi
test -f "$PANEL_HOME/refreshed" || exit 2
acf="$PANEL_HOME/palworld/steamapps/appmanifest_2394010.acf"
if test -f "$acf"; then echo 'Access Denied'; exit 1; fi
echo 'Update state (0x61) downloading, progress: 50.00 (500000 / 1000000)'
echo '"StateFlags" "4" "2394012" { "manifest" "18446744073709551614" }' > "$acf"`)
	if _, err := p.update("apply"); err != nil {
		t.Fatal(err)
	}
	stale, err := filepath.Glob(p.manifest + ".stale-*")
	must(t, err)
	if len(stale) != 1 || p.updateStatus()["phase"] != "complete" || unitState(p.gameService) != "inactive" {
		t.Fatal("unexpected recovery state")
	}
	if !strings.Contains(progressMessage("Update state (0x61) downloading, progress: 50.00 (500000 / 1000000)"), "50.00%") {
		t.Fatal("missing progress")
	}
}

func TestFailedSteamRestoresRunningService(t *testing.T) {
	p := testPanel(t)
	t.Setenv("STEAMCMD_RETRIES", "1")
	t.Setenv("AUTO_UPDATE_WARN_MINUTES", "0")
	must(t, writeFile(path(p.home, p.gameService), []byte("active")))
	script(t, p.steamcmd, `test "$(cat "$PANEL_HOME/palworld.service")" = inactive
echo "content servers unreachable" >&2
exit 1`)
	task := newTask(p.updateFile, p.updateLog, "running")
	task.data["latest_manifest"] = "123"
	if err := p.applyUpdate(task); err == nil || !strings.Contains(err.Error(), "content servers unreachable") || unitState(p.gameService) != "active" {
		t.Fatal(err)
	}
	t.Setenv("RCON_SAVE_REQUIRED", "true")
	if err := p.applyUpdate(task); err == nil || !strings.Contains(err.Error(), "RCON save failed") || unitState(p.gameService) != "active" {
		t.Fatal(err)
	}
}

func TestSteamWatchdogStopsChildren(t *testing.T) {
	// An exited parent can leave the output pipe open in a child.
	cmd := exec.Command("/bin/sh", "-c", `trap '' TERM
sleep 10 &
exit 0`)
	start := time.Now()
	output := steamOutput{line: func(string) {}}
	err := steamAttempt(cmd, 150*time.Millisecond, 50*time.Millisecond, &output)
	if err == nil || !strings.Contains(err.Error(), "超时") || time.Since(start) > 3*time.Second {
		t.Fatalf("watchdog: %v, %s", err, time.Since(start))
	}
}

type fakeEngine func(*http.Request) (*http.Response, error)

func (f fakeEngine) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDockerReconcileCurrentMarkerOnly(t *testing.T) {
	p := testPanel(t)
	p.docker = &http.Client{Transport: fakeEngine(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/json") {
			t.Errorf("unexpected Docker action: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"State":{"Status":"exited"}}`))}, nil
	})}
	must(t, writeFile(p.manifest, []byte(`"StateFlags" "4" "2394012" { "manifest" "201" }`)))
	for _, id := range []string{"earlier", "current"} {
		must(t, saveJSON(p.updateFile, object{"phase": "running", "running": true, "initially_running": false, "started_at": "2020-01-02T03:04:05Z", "target_manifest": "201", "request_id": "current"}))
		must(t, saveJSON(p.marker, object{"phase": "starting", "update_success": true, "request_id": id, "updated_at": now()}))
		if _, err := p.startDockerUpdate(); err == nil {
			t.Fatal("duplicate update accepted")
		}
		p.recoverPending()
		p.jobs.Wait()
		result := optional(p.updateFile)
		if result["success"] != (id == "current") || result["running"] != false || exists(p.updateRequest) {
			t.Fatal(result)
		}
	}
}

func TestNativeUpdateLaunch(t *testing.T) {
	p := testPanel(t)
	must(t, saveJSON(p.updateFile, object{"update_available": true}))
	_, err := p.startServiceTask("update.apply")
	must(t, err)
	if strings.TrimSpace(contents(t, path(p.home, "queued"))) != "--no-block start "+p.updateService {
		t.Fatal("synchronous hand-off")
	}
	must(t, os.Remove(path(p.home, "queued")))
	must(t, writeFile(path(p.home, p.autoService), []byte("activating")))
	if _, err = p.startServiceTask("update.apply"); err == nil || exists(path(p.home, "queued")) {
		t.Fatal("overlapping scheduled update")
	}
}
