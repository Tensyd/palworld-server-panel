package panel

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func envLines(data string) map[string]string {
	values := map[string]string{}
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			value = value[1 : len(value)-1]
		} else if unquoted, err := strconv.Unquote(value); err == nil {
			value = unquoted
		}
		values[strings.TrimSpace(key)] = value
	}
	return values
}

func (p *Panel) prepareEnvironment() error {
	if !filepath.IsAbs(p.envFile) {
		return errors.New("PANEL_ENV_FILE 需要绝对路径")
	}
	original, err := readOptionalFile(p.envFile)
	if err != nil {
		return err
	}
	values := envLines(string(original))
	// Keep an existing deployment's paths and password on reinstallation.
	for key, value := range values {
		if value != "" {
			if err = os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	current := New(p.assets)
	defaults := map[string]string{
		"PANEL_USER": current.user, "PANEL_HOME": current.home, "PANEL_DIR": current.data, "PANEL_PORT": env("PANEL_PORT", "8080"),
		"PANEL_ENV_FILE": p.envFile, "PANEL_ROOT_EXEC_DIR": p.execDir, "PALWORLD_DIR": current.game, "PALWORLD_SERVICE": current.gameService,
		"PALWORLD_BACKEND": "systemd", "RCON_HOST": env("RCON_HOST", "127.0.0.1"), "RCON_PORT": env("RCON_PORT", "25575"),
		"RCON_PASSWORD":   env("RCON_PASSWORD", randomID()),
		"PALWORLD_APP_ID": current.appID, "PALWORLD_DEPOT_ID": current.depotID, "STEAMCMD": current.steamcmd,
		"AUTO_UPDATE_ENABLED": env("AUTO_UPDATE_ENABLED", "false"), "MOD_LIBRARY_ROOT": current.mods, "MOD_UPLOAD_MAX_BYTES": strconv.FormatInt(current.modLimit, 10),
		"PALWORLD_MOD_MODE": env("PALWORLD_MOD_MODE", "pak-safe"), "PANEL_ASSET_VERSION": strconv.FormatInt(time.Now().Unix(), 10),
	}
	// Unit files read these values again on every boot. Keep any custom
	// ports and paths passed to the first invocation of install.sh.
	for _, key := range []string{
		"PANEL_BIND", "PANEL_SERVICE", "PANEL_INSTALL_SERVICE", "PANEL_UPDATE_SERVICE", "PANEL_AUTO_UPDATE_SERVICE", "PANEL_UPDATE_TIMER",
		"PALWORLD_PORT", "PALWORLD_QUERY_PORT", "PALWORLD_REST_ENABLED", "PALWORLD_REST_PORT", "PALWORLD_REST_HOST",
		"PALWORLD_REST_PATH", "PALWORLD_REST_USERNAME", "PALWORLD_REST_PASSWORD",
		"SAVE_SLOT_ROOT", "SAVE_UPLOAD_MAX_BYTES", "SAVE_UPLOAD_MAX_EXTRACTED_BYTES", "AUTO_UPDATE_WARN_MINUTES",
	} {
		if v := os.Getenv(key); v != "" {
			defaults[key] = v
		}
	}
	if _, err = current.units(); err != nil {
		return err
	}
	var result strings.Builder
	if len(original) > 0 {
		result.WriteString(strings.TrimRight(string(original), "\r\n") + "\n")
	}
	for _, key := range slices.Sorted(maps.Keys(defaults)) {
		if values[key] != "" {
			continue
		}
		value := defaults[key]
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("%s 包含换行符", key)
		}
		if err = os.Setenv(key, value); err != nil {
			return err
		}
		if strings.ContainsAny(value, " \t\"'\\") {
			value = strconv.Quote(value)
		}
		fmt.Fprintf(&result, "%s=%s\n", key, value)
	}
	if err := atomicWrite(p.envFile, []byte(result.String()), 0600); err != nil {
		return err
	}
	return nil
}

// deploy/ is the default install and the single source of systemd templates.
func (p *Panel) units() (map[string]string, error) {
	if !regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`).MatchString(p.user) || p.user == "root" {
		return nil, errors.New("运行用户无效")
	}
	validName := regexp.MustCompile(`^[a-zA-Z0-9_@.-]+\.(service|timer)$`)
	for _, unit := range []string{p.gameService, p.panelService, p.updateService, p.autoService, p.installService, p.timer} {
		if !validName.MatchString(unit) {
			return nil, errors.New("systemd 单元名称无效")
		}
	}
	simplePath := regexp.MustCompile(`^/[a-zA-Z0-9_./-]+$`)
	for _, dir := range []string{p.game, p.home, p.data, p.saves, p.envFile, p.execDir, filepath.Dir(p.steamcmd)} {
		if !simplePath.MatchString(dir) || dir != filepath.Clean(dir) || dir == "/" {
			return nil, fmt.Errorf("部署路径无效：%q", dir)
		}
	}
	for _, dir := range []string{p.home, p.data, p.game, p.saves, filepath.Dir(p.steamcmd)} {
		if within(p.execDir, dir) || within(p.envFile, dir) {
			return nil, errors.New("程序及环境文件必须独立于运行用户的数据目录")
		}
	}
	replacer := strings.NewReplacer(
		"/home/demo/palworld-panel", p.data, "/home/demo/palworld", p.game, "/home/demo", p.home,
		"/usr/local/lib/palworld-panel", p.execDir, "/etc/palworld-panel.env", p.envFile,
		"palworld-panel-install.service", p.installService, "palworld-panel-auto-update.service", p.autoService,
		"palworld-panel-update.service", p.updateService, "palworld-panel-update.timer", p.timer,
		"palworld-panel.service", p.panelService, "palworld.service", p.gameService, "demo", p.user)
	files, err := fs.ReadDir(p.assets, "deploy")
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, file := range files {
		if file.IsDir() || !(validName.MatchString(file.Name()) || file.Name() == "palworld-panel.sudoers") {
			continue
		}
		data, err := fs.ReadFile(p.assets, path("deploy", file.Name()))
		if err != nil {
			return nil, err
		}
		name := replacer.Replace(file.Name())
		if _, ok := result[name]; ok {
			return nil, fmt.Errorf("systemd 单元名称重复：%s", name)
		}
		result[name] = replacer.Replace(string(data))
	}
	return result, nil
}

func (p *Panel) installUnits() error {
	units, err := p.units()
	if err != nil {
		return err
	}
	if _, err = command(30*time.Second, false, "id", "-u", p.user); err != nil {
		if _, err = command(time.Minute, false, "useradd", "-m", "-d", p.home, "-s", "/bin/bash", p.user); err != nil {
			return err
		}
	}
	if err = p.prepareData(); err != nil {
		return err
	}
	sudoers := "/etc/sudoers.d/palworld-panel"
	candidate := filepath.Dir(sudoers) + "/.panel-" + randomID()
	defer os.Remove(candidate)
	if err = atomicWrite(candidate, []byte(units["palworld-panel.sudoers"]), 0440); err != nil {
		return err
	}
	if _, err = command(20*time.Second, false, "visudo", "-cf", candidate); err != nil {
		return err
	}
	delete(units, "palworld-panel.sudoers")
	for name, contents := range units {
		if err = atomicWrite(path("/etc/systemd/system", name), []byte(contents), 0644); err != nil {
			return err
		}
	}
	if err = os.Rename(candidate, sudoers); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", p.panelService}, {"enable", p.gameService}, {"enable", "--now", p.timer}} {
		if _, err = systemctl(true, args...); err != nil {
			return err
		}
	}
	return nil
}
