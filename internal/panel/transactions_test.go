package panel

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwitchAndInterruptedRecovery(t *testing.T) {
	p := testPanel(t)
	old := strings.Repeat("A", 32)
	live := path(p.active, old, "Level.sav")
	oldINI := "[/Script/Pal.PalGameInstance]\r\nDedicatedServerName=" + old + "\r\n"
	must(t, writeFile(live, []byte("old world")))
	must(t, writeFile(p.gameUser, []byte(oldINI)))
	meta, err := p.createSlot("新世界", "next", "", "", false)
	must(t, err)
	// Save and restore the precise state after the swap but before commit.
	tx := saveOperation{Slot: "next", HadWorlds: true, UserINI: []byte(oldINI), Metadata: []byte(contents(t, path(p.slots, "next", "metadata.json")))}
	must(t, saveJSON(path(p.saveTxn, "operation.json"), tx))
	must(t, writeFile(path(p.saveTxn, "swapping"), nil))
	must(t, os.Rename(p.active, path(p.saveTxn, "previous")))
	must(t, writeFile(path(p.active, "partial"), []byte("new world")))
	must(t, writeFile(p.gameUser, []byte("changed")))
	must(t, saveJSON(p.activeSlot, object{"slot_id": "next"}))
	if _, err := p.acquire("other"); !errors.Is(err, errBusy) {
		t.Fatal(err)
	}
	p.recoverPending()
	p.jobs.Wait()
	if exists(p.saveTxn) || exists(p.activeSlot) || contents(t, live) != "old world" || contents(t, p.gameUser) != oldINI {
		t.Fatal("old state was not restored")
	}
	result, err := p.switchSlot("next")
	must(t, err)
	backup := result["backup"].(object)
	worldBackup := path(slotData(path(p.backups, text(backup["id"]))), old, "Level.sav")
	if contents(t, worldBackup) != "old world" || result["running"] != false || p.currentWorld() != meta["world_id"] || exists(live) {
		t.Fatal(result)
	}
	if localWorld([]byte(contents(t, p.gameUser))) != meta["world_id"] {
		t.Fatal("switch left the current PalServer section unset")
	}
	must(t, writeFile(p.gameUser, []byte(oldINI+localSettings+"\r\nDedicatedServerName="+text(meta["world_id"])+"\r\n")))
	if p.currentWorld() != meta["world_id"] {
		t.Fatal("legacy key overrode PalGameLocalSettings")
	}
	if _, err = p.deleteSlot("next"); err == nil {
		t.Fatal("active slot can be removed")
	}
}

func TestFailedCopyDoesNotPublishBackup(t *testing.T) {
	p := testPanel(t)
	must(t, makedir(p.active))
	must(t, os.Symlink(t.TempDir(), path(p.active, "link")))
	if _, err := p.backup("test"); err == nil {
		t.Fatal("backup followed link")
	}
	entries, err := os.ReadDir(p.backups)
	must(t, err)
	if len(entries) != 0 {
		t.Fatal("partial backup visible")
	}
}

func TestLegacyModsAndRollbackRetry(t *testing.T) {
	p := testPanel(t)
	c, err := p.loadCatalog()
	must(t, err)
	if len(c.Mods) != 0 || exists(p.game) {
		t.Fatal("listing created the game directory")
	}
	must(t, writeFile(path(p.game, "PalServer.sh"), []byte("game")))
	for _, base := range []string{"A", "AB"} {
		must(t, writeFile(path(p.pakDir, base+".pak"), []byte(base)))
	}
	info := path(p.workshop, "Workshop", "Info.json")
	must(t, writeFile(info, []byte(`{"PackageName":"Workshop","Version":7}`)))
	c, err = p.loadCatalog()
	must(t, err)
	_, err = p.changeMod(c, "disable", "a")
	must(t, err)
	must(t, saveJSON(p.catalog, c))
	job := modJob{ID: randomID(), Running: true}
	must(t, p.prepareMods(c, &job))
	must(t, p.swapMods())
	if exists(info) || exists(path(p.pakDir, "A.pak")) || contents(t, path(p.pakDir, "AB.pak")) != "AB" {
		t.Fatal("unexpected deployment")
	}
	for range 2 {
		must(t, p.rollbackMods())
		if !exists(info) || contents(t, path(p.pakDir, "A.pak")) != "A" {
			t.Fatal("rollback lost original files")
		}
	}
	must(t, finishTransaction(p.modTxn))
	_, err = p.launchDeployment("test")
	must(t, err)
	p.jobs.Wait()
	c, err = p.loadCatalog()
	must(t, err)
	if result := optional(p.job); result["success"] != true || result["server_running"] != false || len(p.pending(c)) != 0 {
		t.Fatal(result)
	}
	e := c.Mods["workshop"]
	if exists(info) || e.Revision == "" || !exists(path(p.mods, "packages", e.Revision, "Info.json")) {
		t.Fatal("Workshop archive missing")
	}
}

func TestSaveUploadWorkflow(t *testing.T) {
	p := testPanel(t)
	if !regular(p.worker) {
		t.Skip("run make test to include the Rust worker")
	}
	handler, err := p.Handler()
	must(t, err)
	world := strings.Repeat("b", 32)
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	file, err := zw.Create("export/SaveGames/0/" + world + "/Level.sav")
	must(t, err)
	_, err = file.Write([]byte("save"))
	must(t, err)
	must(t, zw.Close())
	for _, test := range []struct {
		limit int64
		want  int
	}{{10, 400}, {1024, 200}, {1024, 400}} {
		p.saveLimit = test.limit
		var data bytes.Buffer
		writer := multipart.NewWriter(&data)
		file, err := writer.CreateFormFile("file", "save.zip")
		must(t, err)
		_, err = file.Write(zipped.Bytes())
		must(t, err)
		must(t, writer.WriteField("name", "saved"))
		must(t, writer.Close())
		req := httptest.NewRequest(http.MethodPost, "/api/saves/upload_slot", &data)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var result object
		must(t, json.Unmarshal(rec.Body.Bytes(), &result))
		if rec.Code != test.want || result["success"] != (test.want == 200) {
			t.Fatalf("%d: %v", rec.Code, result)
		}
		entries, err := os.ReadDir(p.imports)
		must(t, err)
		if len(entries) != 0 {
			t.Fatal("upload staging leaked")
		}
	}
	name := filepath.Join(slotData(path(p.slots, "saved")), strings.ToUpper(world), "Level.sav")
	if contents(t, name) != "save" {
		t.Fatal("invalid imported world")
	}
}
