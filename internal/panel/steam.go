package panel

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var steamProgress = regexp.MustCompile(`Update state \(0x[0-9a-fA-F]+\) (\w+)[^:]*progress: ([0-9.]+) \(([0-9]+) / ([0-9]+)\)`)
var fatalSteam = regexp.MustCompile(`(?i)access denied|missing content manifest|failed to install app|no subscription|content servers unreachable|state is 0x6\b`)
var staleSteam = regexp.MustCompile(`(?i)access denied|missing content manifest|state is 0x6\b`)

func progressMessage(line string) string {
	m := steamProgress.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	labels := map[string]string{"downloading": "下载中", "verifying": "校验中", "preallocating": "预分配中"}
	message := first(labels[strings.ToLower(m[1])], "更新中") + " " + m[2] + "%"
	done, _ := strconv.ParseFloat(m[3], 64)
	total, _ := strconv.ParseFloat(m[4], 64)
	if total > 0 {
		message += fmt.Sprintf(" (%.1f/%.1f GB)", done/1e9, total/1e9)
	}
	return message
}

type steamOutput struct {
	pending      []byte
	tail         []string
	fatal, stale bool
	line         func(string)
}

// Stdout and stderr share this writer. Limit both the retained tail and an
// unfinished line so a long install cannot accumulate its entire log in RAM.
func (o *steamOutput) Write(data []byte) (int, error) {
	o.pending = append(o.pending, data...)
	for len(o.pending) > 0 {
		n := bytes.IndexAny(o.pending, "\r\n")
		if n < 0 {
			if len(o.pending) < 65536 {
				break
			}
			n = 65535
		}
		o.record(string(o.pending[:n]))
		o.pending = o.pending[n+1:]
	}
	return len(data), nil
}

func (o *steamOutput) record(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	o.fatal = o.fatal || fatalSteam.MatchString(line)
	o.stale = o.stale || staleSteam.MatchString(line)
	o.tail = append(o.tail, line)
	if len(o.tail) > 8 {
		o.tail = o.tail[1:]
	}
	o.line(line)
}

func steamAttempt(cmd *exec.Cmd, timeout, grace time.Duration, out *steamOutput) error {
	if timeout <= 0 {
		return errors.New("SteamCMD 超时")
	}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	defer func() {
		out.record(string(out.pending))
		out.pending = nil
	}()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		// The shell can exit before a child closes its inherited pipes.
		// Signal the entire process group even after its leader has exited.
		group := -cmd.Process.Pid
		_ = syscall.Kill(group, syscall.SIGTERM)
		deadline := time.Now().Add(grace)
		for time.Now().Before(deadline) && syscall.Kill(group, 0) == nil {
			time.Sleep(50 * time.Millisecond)
		}
		if syscall.Kill(group, 0) == nil {
			_ = syscall.Kill(group, syscall.SIGKILL)
		}
		<-done
		return errors.New("SteamCMD 超时")
	}
}

func (p *Panel) steamCommand(args ...string) *exec.Cmd {
	if flag("STEAMCMD_TCP", true) {
		args = append([]string{"-tcp"}, args...)
	}
	return exec.Command(p.steamcmd, append(args, "+quit")...)
}

func (p *Panel) resetManifest() error {
	if !regular(p.manifest) {
		return nil
	}
	if !regexp.MustCompile(`^[0-9]+$`).MatchString(p.appID) {
		return invalid("无效的 Steam App ID")
	}
	suffix := ".stale-" + stamp()
	if err := os.Rename(p.manifest, p.manifest+suffix); err != nil {
		return err
	}
	for _, name := range []string{"downloading", "temp"} {
		dir := path(p.game, "steamapps", name, p.appID)
		if !exists(dir) {
			continue
		}
		if err := safeDir(p.game, dir); err != nil {
			return err
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return nil
}

// PalServer.sh copies steamclient.so only if the runtime file is absent.
// Refresh the original copy after Steam updates the depot. Leave a custom
// library or symlink alone.
func (p *Panel) clientPaths() (string, string) {
	return path(p.game, "linux64", "steamclient.so"), path(p.game, "Pal", "Binaries", "Linux", "steamclient.so")
}

func (p *Panel) stockClient() bool {
	src, dst := p.clientPaths()
	return regular(src) && regular(dst) && exec.Command("cmp", "-s", src, dst).Run() == nil
}

func (p *Panel) refreshClient() error {
	src, dst := p.clientPaths()
	if !regular(src) || !regular(dst) || p.stockClient() {
		return nil
	}
	tmp := dst + ".tmp-" + randomID()
	defer os.Remove(tmp)
	if err := copyFile(src, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func (p *Panel) runSteam(t *task, target string) error {
	refreshClient := p.stockClient()
	attempts := max(1, integer("STEAMCMD_RETRIES", 3))
	timeout := max(time.Second, seconds("STEAMCMD_ATTEMPT_TIMEOUT", 1800))
	grace := max(time.Millisecond, seconds("STEAMCMD_TERMINATE_GRACE", 10))
	step := "update"
	if target == "" {
		step = "palworld"
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		prefix := fmt.Sprintf("SteamCMD 第 %d/%d 次", attempt, attempts)
		if err := t.step(step, "active", prefix+"，正在连接 Steam"); err != nil {
			return err
		}
		last := ""
		output := steamOutput{line: func(line string) {
			_ = appendLine(t.log, now()+" steamcmd: "+line)
			if msg := progressMessage(line); msg != "" && msg != last {
				last = msg
				_ = t.step(step, "active", prefix+"，"+msg)
			}
		}}
		// A fresh Steam account cache can report "Missing configuration"
		// if app_info_update and app_update run in the same session.
		deadline := time.Now().Add(timeout)
		refresh := p.steamCommand("+login", "anonymous", "+app_info_update", "1")
		err := steamAttempt(refresh, timeout, grace, &output)
		installing := err == nil && !output.fatal
		if installing {
			install := p.steamCommand("+@sSteamCmdForcePlatformType", "linux", "+@sSteamCmdForcePlatformBitness", "64",
				"+force_install_dir", p.game, "+login", "anonymous", "+app_update", p.appID, "validate")
			err = steamAttempt(install, time.Until(deadline), grace, &output)
		}
		local := p.localManifest()
		stale := installing && (output.stale || local.flags == "2" || local.flags == "6")
		if err == nil && !stale && !output.fatal && local.complete() && (target == "" || target == local.id) {
			if refreshClient {
				return p.refreshClient()
			}
			return nil
		}
		if attempt == attempts {
			reason := first(text(err), "清单不匹配或 SteamCMD 报告错误")
			return fmt.Errorf("SteamCMD 更新失败（%d 次尝试，%s）。本地 manifest=%s，目标=%s。最后输出：%s", attempts, reason, local.id, target, strings.Join(output.tail, "\n"))
		}
		if stale {
			if err = p.resetManifest(); err != nil {
				return err
			}
			if err = t.step(step, "active", prefix+"发现本地清单损坏，已重置，立即重试"); err != nil {
				return err
			}
		} else {
			delay := seconds("STEAMCMD_RETRY_DELAY", 30)
			msg := fmt.Sprintf("%s 未成功，%s 后自动重试（还有 %d 次机会）", prefix, delay, attempts-attempt)
			if err = t.step(step, "active", msg); err != nil {
				return err
			}
			time.Sleep(delay)
		}
	}
	return errors.New("SteamCMD 未完成")
}
