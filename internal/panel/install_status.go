package panel

import (
	"net/url"
	"os"
	"os/exec"
	"strings"
)

func available(name string) bool { _, err := exec.LookPath(name); return err == nil }

func (p *Panel) installChecks() object {
	release, _ := os.ReadFile("/etc/os-release")
	content := string(release)
	return object{
		"is_root": os.Geteuid() == 0, "os_supported": strings.Contains(content, "ID=ubuntu") || strings.Contains(content, "ID=debian") || strings.Contains(content, "ID_LIKE=debian"),
		"systemd": directory("/run/systemd/system") && available("systemctl"), "apt_get": available("apt-get"),
		"curl": available("curl"), "tar": available("tar"), "steamcmd_installed": regular(p.steamcmd),
		"palworld_installed": regular(path(p.game, "PalServer.sh")), "palworld_manifest": regular(p.manifest),
		"panel_installed": regular(path(p.execDir, "panel")), "panel_files": regular(p.worker), "env_file": regular(p.envFile),
		"palworld_service_active": unitState(p.gameService) == "active", "panel_service_active": unitState(p.panelService) == "active",
	}
}

func (p *Panel) installStatus() object {
	if p.docker == nil {
		state := p.systemdTask(p.installFile, p.installService)
		state["log_tail"] = tail(p.installLog, 100)
		return state
	}
	status := p.status()
	checks := object{"docker_backend": true, "palworld_installed": status["installed"], "palworld_manifest": regular(p.manifest),
		"panel_installed": true, "panel_files": regular(p.worker), "env_file": true, "container_running": status["container_running"]}
	if status["error"] == nil {
		location := env("STEAMCMD_DIR", "/steamcmd")
		body, err := p.dockerRequest("HEAD", "archive?path="+url.QueryEscape(path(location, "steamcmd.sh")))
		checks["steamcmd_installed"] = err == nil
		if err == nil {
			body.Close()
		}
	}
	running, installed := status["container_running"] == true, status["installed"] == true
	docker, install := "error", "active"
	msg := "Palworld container stopped"
	if running {
		docker, msg = "done", "Palworld container running"
	}
	if installed {
		install = "done"
	}
	return object{"backend": "docker", "running": running && !installed, "service_active": false,
		"phase": status["phase"], "message": status["message"], "success": status["phase"] != "failed" && status["phase"] != "error",
		"panel_user": "container", "panel_dir": p.data, "palworld_dir": p.game, "steamcmd": "inside palworld container",
		"checks":   checks,
		"steps":    []object{{"name": "docker", "status": docker, "message": msg}, {"name": "install", "status": install, "message": status["message"]}},
		"log_tail": p.logs(80)}
}

func (p *Panel) newInstallTask(phase string) *task {
	t := newTask(p.installFile, p.installLog, phase)
	t.data["panel_user"], t.data["panel_dir"], t.data["palworld_dir"], t.data["steamcmd"] = p.user, p.data, p.game, p.steamcmd
	return t
}

func (p *Panel) checkInstall() (string, error) {
	if p.docker != nil {
		return "Docker Compose 部署模式检查完成", nil
	}
	lock, err := p.acquire("install-check")
	if err != nil {
		return "", err
	}
	defer lock.Close()
	t := p.newInstallTask("checking")
	t.data["checks"] = p.installChecks()
	return "环境检查已完成", t.finish("checked", "环境检查已完成", nil)
}
