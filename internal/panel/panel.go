package panel

import (
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tensyd/palworld-server-panel/internal/rcon"
)

type object = map[string]any

type Panel struct {
	assets                                                                       fs.FS
	backend, container, user, home, game, data                                   string
	saved, active, configDir, gameUser, settings, defaults, configBackups        string
	saves, slots, imports, backups, activeSlot, saveTxn                          string
	mods, catalog, job, pakDir, workshop, modTxn                                 string
	auditFile, updateFile, installFile, updateLog, installLog, installRequest    string
	marker, steamLog, updateRequest, manifest, appID, depotID, steamcmd          string
	gameService, panelService, installService, updateService, autoService, timer string
	envFile, execDir, worker                                                     string
	saveLimit, extractionLimit, modLimit                                         int64
	rcon                                                                         rcon.Client
	players                                                                      playerCache
	version                                                                      versionCache
	docker                                                                       *http.Client
	streams                                                                      chan struct{}
	jobs                                                                         sync.WaitGroup
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func flag(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "yes", "true", "on":
		return true
	case "":
		return fallback
	default:
		return false
	}
}

func integer(key string, fallback int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func seconds(key string, fallback float64) time.Duration {
	n, err := strconv.ParseFloat(os.Getenv(key), 64)
	if err != nil || !(n >= 0 && n < 1e9) {
		n = fallback
	}
	return time.Duration(n * float64(time.Second))
}

func randomID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func now() string                 { return time.Now().UTC().Format(time.RFC3339Nano) }
func stamp() string               { return time.Now().Format("20060102-150405.000000000") }
func path(parts ...string) string { return filepath.Join(parts...) }

func New(assets fs.FS) *Panel {
	p := &Panel{assets: assets}
	p.user = env("PANEL_USER", "demo")
	p.home = env("PANEL_HOME", path("/home", p.user))
	p.game = env("PALWORLD_DIR", path(p.home, "palworld"))
	p.data = env("PANEL_DIR", path(p.home, "palworld-panel"))
	p.backend = strings.ToLower(env("PALWORLD_BACKEND", env("PANEL_BACKEND", "systemd")))
	p.container = env("PALWORLD_CONTAINER_NAME", "palworld-panel-palworld-1")
	p.saved = path(p.game, "Pal", "Saved")
	p.configDir = path(p.saved, "Config", "LinuxServer")
	p.settings = env("PALWORLD_CONFIG", path(p.configDir, "PalWorldSettings.ini"))
	p.defaults = env("DEFAULT_PALWORLD_SETTINGS", path(p.game, "DefaultPalWorldSettings.ini"))
	p.gameUser = path(p.configDir, "GameUserSettings.ini")
	p.configBackups = env("CONFIG_BACKUP_DIR", path(p.data, "config-backups"))
	p.active = path(p.saved, "SaveGames", "0")
	p.saves = env("SAVE_SLOT_ROOT", path(p.data, "save-slots"))
	p.slots = path(p.saves, "slots")
	p.imports = path(p.saves, "imports")
	p.backups = path(p.saves, "backups")
	p.activeSlot = path(p.saves, "active-slot.json")
	p.saveTxn = path(p.game, ".panel-save-transaction")
	p.mods = env("MOD_LIBRARY_ROOT", path(p.data, "mod-library"))
	p.catalog = path(p.mods, "catalog.json")
	p.job = path(p.mods, "job.json")
	p.pakDir = path(p.game, "Pal", "Content", "Paks", "~mods")
	p.workshop = path(p.game, "Pal", "Content", "Paks", "Mods", "Workshop")
	p.modTxn = path(p.game, ".panel-mod-transaction")
	p.saveLimit = int64(integer("SAVE_UPLOAD_MAX_BYTES", 1<<30))
	p.extractionLimit = int64(integer("SAVE_UPLOAD_MAX_EXTRACTED_BYTES", 2<<30))
	p.modLimit = int64(integer("MOD_UPLOAD_MAX_BYTES", 1<<30))
	p.auditFile = env("AUDIT_LOG", path(p.data, "audit.log"))
	p.updateFile = env("PANEL_UPDATE_STATUS", path(p.data, "update-status.json"))
	p.updateLog = env("PANEL_UPDATE_LOG", path(p.data, "update.log"))
	p.installFile = env("PANEL_INSTALL_STATUS", path(p.data, "install-status.json"))
	p.installLog = env("PANEL_INSTALL_LOG", path(p.data, "install.log"))
	p.installRequest = env("PANEL_INSTALL_REQUEST", path(p.data, "install-request.json"))
	p.updateRequest = env("PALWORLD_UPDATE_REQUEST_FILE", path(p.game, ".panel-update-request"))
	p.marker = env("PALWORLD_INSTALL_STATUS_FILE", path(p.game, ".panel-install-status.json"))
	p.steamLog = env("STEAMCMD_UPDATE_LOG", path(p.game, ".panel-steamcmd-update.log"))
	p.appID = env("PALWORLD_APP_ID", "2394010")
	p.depotID = env("PALWORLD_DEPOT_ID", "2394012")
	p.manifest = path(p.game, "steamapps", "appmanifest_"+p.appID+".acf")
	p.steamcmd = env("STEAMCMD", path(env("STEAMCMD_DIR", path(p.home, "steamcmd")), "steamcmd.sh"))
	p.gameService = env("PALWORLD_SERVICE", "palworld.service")
	p.panelService = env("PANEL_SERVICE", "palworld-panel.service")
	p.installService = env("PANEL_INSTALL_SERVICE", "palworld-panel-install.service")
	p.updateService = env("PANEL_UPDATE_SERVICE", "palworld-panel-update.service")
	p.autoService = env("PANEL_AUTO_UPDATE_SERVICE", "palworld-panel-auto-update.service")
	p.timer = env("PANEL_UPDATE_TIMER", "palworld-panel-update.timer")
	p.envFile = env("PANEL_ENV_FILE", "/etc/palworld-panel.env")
	p.execDir = env("PANEL_ROOT_EXEC_DIR", "/usr/local/lib/palworld-panel")
	executable, _ := os.Executable()
	p.worker = env("PANEL_FILES_BIN", path(filepath.Dir(executable), "panel-files"))
	p.rcon = rcon.Client{Address: net.JoinHostPort(env("RCON_HOST", "127.0.0.1"), env("RCON_PORT", "25575")), Password: os.Getenv("RCON_PASSWORD"), Timeout: max(time.Millisecond, seconds("RCON_TIMEOUT_SECONDS", 10))}
	p.streams = make(chan struct{}, max(1, integer("LOG_STREAM_MAX_CLIENTS", 2)))
	if p.backend == "docker" {
		p.docker = dockerClient()
	}
	return p
}
