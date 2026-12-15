package panel

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (p *Panel) install(mode string) error {
	switch mode {
	case "check":
		if _, err := p.checkInstall(); err != nil {
			return err
		}
		return printJSON(p.installStatus())
	case "user-request":
		pending := optional(p.installRequest)
		mode = field(pending, "action")
		if mode != "install-palworld" && mode != "repair" {
			return errors.New("缺少有效安装请求")
		}
		return p.installAsUser(mode)
	case "user-repair", "user-install-palworld":
		return p.installAsUser(strings.TrimPrefix(mode, "user-"))
	case "service", "repair", "install-palworld", "install-panel":
		if os.Geteuid() != 0 {
			return errors.New("原生部署需要 root 权限")
		}
		return p.bootstrap(mode)
	default:
		return errors.New("unknown install command")
	}
}

func (p *Panel) installSteam() error {
	if regular(p.steamcmd) {
		return nil
	}
	dir := filepath.Dir(p.steamcmd)
	if err := makedir(dir); err != nil {
		return err
	}
	file := path(dir, ".steam-"+randomID()+".tar.gz")
	defer os.Remove(file)
	if _, err := command(5*time.Minute, false, "curl", "-fsSL", "--retry", "3", "https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz", "-o", file); err != nil {
		return err
	}
	if _, err := command(2*time.Minute, false, "tar", "-xzf", file, "-C", dir); err != nil {
		return err
	}
	if !regular(p.steamcmd) {
		return errors.New("未找到 steamcmd.sh")
	}
	return nil
}

// The root entrypoint owns unit files and packages only. SteamCMD, mutable
// state, game configuration and any data from the web UI run as PANEL_USER.
func (p *Panel) installAsUser(mode string) (err error) {
	if os.Geteuid() == 0 {
		return errors.New("游戏文件操作必须使用非 root 运行用户")
	}
	lock, err := p.workerLock("install-" + mode)
	if err != nil {
		return err
	}
	defer lock.Close()
	t := p.newInstallTask(mode)
	defer func() {
		err = t.finish("complete", "安装环境已就绪", err)
		p.audit("", "install."+mode, err == nil, object{"message": t.data["message"]})
	}()
	if err = t.step("environment", "done", "已检查运行环境"); err != nil {
		return err
	}
	if err = t.step("user", "done", p.user); err != nil {
		return err
	}
	if err = t.step("panel", "done", "面板程序已安装"); err != nil {
		return err
	}
	if mode == "install-palworld" {
		running, err := p.running()
		if err != nil {
			return err
		}
		if running {
			return errors.New("请先停止游戏服务，再安装或校验服务端")
		}
		if err = t.run("steamcmd", "安装 SteamCMD", p.installSteam); err != nil {
			return err
		}
		if _, err = p.backupIfPresent("before-install"); err != nil {
			return err
		}
		if err = p.runSteam(t, ""); err != nil {
			return err
		}
		if !regular(path(p.game, "PalServer.sh")) {
			return errors.New("SteamCMD 未生成 PalServer.sh")
		}
		if err = t.step("palworld", "done", "Palworld 服务端已安装"); err != nil {
			return err
		}
	}
	if err = t.run("config", "写入游戏配置", func() error { return p.ConfigureGame(false) }); err != nil {
		return err
	}
	t.data["checks"] = p.installChecks()
	return t.step("systemd", "done", "服务文件已就绪")
}

func (p *Panel) bootstrap(mode string) error {
	if err := p.prepareEnvironment(); err != nil {
		return err
	}
	configured := New(p.assets)
	if err := configured.installUnits(); err != nil {
		return err
	}
	workerMode := "--user-" + mode
	if mode == "install-panel" {
		workerMode = "--user-repair"
	} else if mode == "service" {
		workerMode = "--user-request"
	}
	cmd := exec.Command("runuser", "-u", configured.user, "--", path(configured.execDir, "panel"), "install", workerMode)
	cmd.Dir = configured.data
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("安装任务执行失败：%w", err)
	}
	if mode == "install-panel" {
		_, err := systemctl(true, "restart", configured.panelService)
		return err
	}
	return nil
}
