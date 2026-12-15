package panel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func command(timeout time.Duration, privileged bool, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if privileged && os.Geteuid() != 0 {
		args = append([]string{"-n", name}, args...)
		name = "sudo"
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var output, diagnostics bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &diagnostics
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if err != nil && diagnostics.Len() > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(diagnostics.String()))
	}
	return strings.TrimRight(output.String(), "\r\n"), err
}

func systemctl(privileged bool, args ...string) (string, error) {
	timeout := 10 * time.Second
	if privileged {
		timeout = 100 * time.Second
	}
	return command(timeout, privileged, env("SYSTEMCTL", "/usr/bin/systemctl"), args...)
}

func unitState(unit string) string {
	state, _ := systemctl(false, "is-active", unit)
	return strings.TrimSpace(state)
}

func busy(state string) bool {
	return slices.Contains([]string{"active", "activating", "reloading", "deactivating"}, state)
}

func (p *Panel) status() object {
	if p.docker != nil {
		return p.dockerStatus()
	}
	running := unitState(p.gameService) == "active"
	result := object{"backend": "systemd", "service_name": p.gameService, "running": running, "pid": "", "start_time": ""}
	if running {
		fields, _ := systemctl(false, "show", p.gameService, "--property=MainPID,ActiveEnterTimestamp")
		for line := range strings.SplitSeq(fields, "\n") {
			name, value, _ := strings.Cut(line, "=")
			switch name {
			case "MainPID":
				result["pid"] = value
			case "ActiveEnterTimestamp":
				result["start_time"] = value
			}
		}
	}
	return result
}

// A responsive game and a stopped process are different probes. Writes must
// stop on unknown, paused, restarting or transitional states.
func (p *Panel) running() (bool, error) {
	var state string
	if p.docker != nil {
		inspection, err := p.inspect()
		if err != nil {
			return false, err
		}
		state = inspection.State.Status
	} else {
		state = unitState(p.gameService)
	}
	switch state {
	case "active", "running":
		return true, nil
	case "inactive", "failed", "exited", "created", "dead":
		return false, nil
	default:
		return false, fmt.Errorf("无法确认游戏是否已停止，服务状态为 %q", state)
	}
}

func (p *Panel) action(action string) error {
	if !slices.Contains([]string{"start", "stop", "restart"}, action) {
		return invalid("无效服务操作")
	}
	var err error
	if p.docker != nil {
		err = p.dockerAction(action)
	} else {
		_, err = systemctl(true, action, p.gameService)
	}
	if err != nil {
		return err
	}
	deadline := time.Now().Add(seconds("PANEL_SERVICE_TIMEOUT_SECONDS", 90))
	for {
		running, err := p.running()
		if err == nil && running == (action != "stop") {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("服务操作 %s 后未进入预期状态", action)
		}
		time.Sleep(time.Second)
	}
}

func (p *Panel) restoreRunning(want bool) error {
	running, err := p.running()
	if err != nil {
		// A bad MOD can put an auto-restarting container in a restart
		// loop. Stop it explicitly, then verify it is safe to roll back.
		if !want && p.docker != nil {
			if state, probe := p.inspect(); probe == nil && state.State.Status == "restarting" {
				return p.action("stop")
			}
		}
		return err
	}
	if running != want {
		action := "stop"
		if want {
			action = "start"
		}
		if err = p.action(action); err != nil {
			return err
		}
	}
	if !want {
		return nil
	}
	deadline := time.Now().Add(seconds("PANEL_SERVICE_TIMEOUT_SECONDS", 90))
	for p.status()["running"] != true {
		if time.Now().After(deadline) {
			return errors.New("Palworld 未在限定时间内恢复就绪")
		}
		time.Sleep(time.Second)
	}
	return nil
}

func (p *Panel) rconListening() bool {
	conn, err := net.DialTimeout("tcp", p.rcon.Address, 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// A simple systemd service becomes active before the game loads its files.
// If RCON worked before a live swap, keep the rollback copy until the new
// process also opens that port. Docker already performs this readiness probe.
func (p *Panel) resumeAfterSwap(wasRunning, hadRCON bool) error {
	if err := p.restoreRunning(wasRunning); err != nil {
		return err
	}
	if p.docker != nil || !wasRunning || !hadRCON {
		return nil
	}
	deadline := time.Now().Add(seconds("PANEL_SERVICE_TIMEOUT_SECONDS", 90))
	for !p.rconListening() {
		if time.Now().After(deadline) {
			return errors.New("游戏未在限定时间内恢复 RCON")
		}
		time.Sleep(time.Second)
	}
	return nil
}

func (p *Panel) fixOwnership() error {
	if p.docker != nil {
		return nil
	}
	for _, dir := range []string{filepath.Dir(p.active), p.configDir} {
		if !exists(dir) {
			continue
		}
		if err := safeDir(p.game, dir); err != nil {
			return err
		}
		if _, err := command(time.Minute, true, env("CHOWN", "/usr/bin/chown"), "-R", p.user+":"+p.user, dir); err != nil {
			return err
		}
	}
	return nil
}

func (p *Panel) logs(count int) []string {
	count = min(300, max(1, count))
	var output string
	var err error
	if p.docker != nil {
		output, err = p.dockerLogs(count)
	} else {
		output, err = command(15*time.Second, true, env("JOURNALCTL", "/usr/bin/journalctl"), "-u", p.gameService, "-n", strconv.Itoa(count), "--no-pager", "--output=cat")
	}
	if err != nil {
		return []string{"Unable to read logs: " + err.Error()}
	}
	if output == "" {
		return []string{"No log entries available"}
	}
	return strings.Split(strings.TrimRight(output, "\n"), "\n")
}
