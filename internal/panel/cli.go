package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func (p *Panel) Run(args []string) error {
	if len(args) == 0 || (len(args) == 1 && args[0] == "serve") {
		return p.serve()
	}
	if len(args) == 2 {
		mode := strings.TrimPrefix(args[1], "--")
		switch args[0] {
		case "update":
			if mode == "check" || mode == "apply" || mode == "auto" {
				message, err := p.update(mode)
				if err != nil {
					message = err.Error()
				}
				p.audit("", "update."+mode, err == nil, object{"message": message})
				if err == nil {
					fmt.Println(message)
				}
				return err
			}
		case "install":
			return p.install(mode)
		}
	}
	if len(args) > 1 && args[0] == "game" {
		return p.gameCommand(args[1:])
	}
	return errors.New("usage: panel [serve | update --check|--apply|--auto | install --check|--repair|--install-palworld|--service]")
}

func (p *Panel) serve() error {
	if p.backend != "systemd" && p.backend != "docker" {
		return errors.New("PALWORLD_BACKEND must be systemd or docker")
	}
	handler, err := p.Handler()
	if err != nil {
		return err
	}
	address := net.JoinHostPort(env("PANEL_BIND", "0.0.0.0"), env("PANEL_PORT", "8080"))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	server := http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	p.recoverPending()
	log.Printf("panel listening on %s (%s)", listener.Addr(), p.backend)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 25*time.Second)
		defer done()
		if err := server.Shutdown(shutdown); err != nil {
			log.Print(err)
			return
		}
		jobsFinished := make(chan struct{})
		go func() { p.jobs.Wait(); close(jobsFinished) }()
		select {
		case <-shutdown.Done():
			log.Print("unfinished jobs will be reconciled on restart")
		case <-jobsFinished:
		}
	}()
	if err = server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

// The game entrypoint shares the same JSON marker and INI writer as the
// panel. The entrypoint expects one field per line, with no shell evaluation.
func (p *Panel) gameCommand(args []string) error {
	switch args[0] {
	case "run":
		return p.runGame()
	case "stock-client":
		fmt.Println(p.stockClient())
		return nil
	case "refresh-client":
		return p.refreshClient()
	case "configure":
		return p.ConfigureGame(true)
	case "read-request":
		req := optional(p.updateRequest)
		mode, id := field(req, "mode"), field(req, "request_id")
		if mode != "update" && mode != "validate" {
			mode = ""
		}
		if strings.ContainsAny(id, "\r\n") {
			id = ""
		}
		fmt.Printf("%s\n%s\n%t\n", mode, id, req["keep_stopped"] == true)
		return nil
	case "write-status":
		if len(args) != 9 {
			return errors.New("invalid game status arguments")
		}
		marker := object{"phase": args[1], "message": args[2], "success": args[3] == "true", "updated_at": now()}
		if args[4] != "" {
			marker["update_success"] = args[4] == "true"
		}
		if args[5] == "true" {
			marker["fallback_used"] = true
		}
		if args[6] != "" {
			code, err := strconv.Atoi(args[6])
			if err != nil {
				return err
			}
			marker["steamcmd_exit_code"] = code
		}
		if args[7] != "" {
			marker["steamcmd_detail"] = args[7]
		}
		if args[8] != "" {
			marker["request_id"] = args[8]
		}
		return saveJSON(p.marker, marker)
	default:
		return errors.New("unknown game command")
	}
}

func printJSON(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
