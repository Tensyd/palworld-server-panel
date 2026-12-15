package panel

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// Run as the unprivileged container init. PalServer.sh launches a child
// instead of exec'ing it, so terminating just the shell can lose progress.
func (p *Panel) runGame() error {
	if os.Geteuid() == 0 {
		return errors.New("refusing to run PalServer as root")
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(stop)
	cmd := exec.Command(path(p.game, "PalServer.sh"), "-port="+env("PALWORLD_PORT", "8211"), "-queryport="+env("PALWORLD_QUERY_PORT", "27015"))
	cmd.Dir, cmd.Stdout, cmd.Stderr = p.game, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-stop:
	}
	local := p.rcon
	local.Timeout = min(local.Timeout, 5*time.Second)
	if saved := local.Run("Save", false); !saved.Success {
		log.Printf("RCON save before stop: %s", saved.Message)
	} else {
		log.Print("Palworld acknowledged save before shutdown")
	}
	if shutdown := local.Run("Shutdown 1", false); shutdown.Success {
		select {
		case err := <-done:
			return err
		case <-time.After(20 * time.Second):
			log.Print("Palworld did not exit after RCON shutdown")
		}
	} else {
		log.Printf("RCON shutdown: %s", shutdown.Message)
	}
	// RCON may not be listening yet, or the game may be stuck. Signal the
	// whole launcher group and stay within Docker's stop grace period.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return <-done
	}
}
