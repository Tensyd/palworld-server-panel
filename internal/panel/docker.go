package panel

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func dockerClient() *http.Client {
	socket := strings.TrimPrefix(env("DOCKER_HOST", "unix:///var/run/docker.sock"), "unix://")
	dialer := net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
		IdleConnTimeout: 90 * time.Second,
	}
	return &http.Client{Transport: transport, Timeout: 105 * time.Second}
}

// Only the configured game container is addressable. Status probes use top
// instead of executing a shell in the game container.
func (p *Panel) dockerRequest(method, suffix string) (io.ReadCloser, error) {
	version := env("DOCKER_API_VERSION", "1.44")
	endpoint := "http://docker/v" + version + "/containers/" + url.PathEscape(p.container) + "/" + suffix
	client := *p.docker
	if method == http.MethodGet || method == http.MethodHead {
		client.Timeout = 10 * time.Second
	}
	req, err := http.NewRequest(method, endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 400 {
		defer response.Body.Close()
		var problem struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&problem)
		return nil, fmt.Errorf("Docker %s: %s", response.Status, problem.Message)
	}
	return response.Body, nil
}

type inspection struct {
	State struct {
		Status                      string
		Running, Paused, Restarting bool
		Pid                         int
		StartedAt                   string
	}
}

func (p *Panel) inspect() (inspection, error) {
	var out inspection
	body, err := p.dockerRequest("GET", "json")
	if err != nil {
		return out, err
	}
	defer body.Close()
	err = json.NewDecoder(body).Decode(&out)
	return out, err
}

func (p *Panel) gameProcess() (bool, error) {
	// Docker uses the PID column to filter the host's process list.
	body, err := p.dockerRequest("GET", "top?ps_args=-eo%20pid,comm")
	if err != nil {
		return false, err
	}
	defer body.Close()
	var table struct{ Processes [][]string }
	if err = json.NewDecoder(body).Decode(&table); err != nil {
		return false, err
	}
	for _, row := range table.Processes {
		if len(row) > 1 && strings.HasPrefix(row[1], "PalServer") {
			return true, nil
		}
	}
	return false, nil
}

func (p *Panel) dockerStatus() object {
	status := object{"backend": "docker", "service_name": p.container, "pid": "", "start_time": "", "running": false, "ready": false, "rcon_ready": false, "container_running": false, "installed": regular(path(p.game, "PalServer.sh"))}
	inspect, err := p.inspect()
	if err != nil {
		status["error"], status["message"], status["phase"] = err.Error(), err.Error(), "error"
		return status
	}
	state := inspect.State
	if state.Pid > 0 {
		status["pid"] = strconv.Itoa(state.Pid)
	}
	if state.Status != "running" {
		status["phase"], status["message"] = "stopped", "Palworld container is stopped"
		if state.Paused || state.Restarting {
			status["phase"] = state.Status
			status["message"] = "Container " + state.Status
		}
		return status
	}
	status["start_time"], status["container_running"] = state.StartedAt, true
	marker := optional(p.marker)
	status["phase"], status["message"] = first(text(marker["phase"]), "installing"), first(text(marker["message"]), "Palworld files are being installed by SteamCMD")
	if status["installed"] != true {
		return status
	}
	status["phase"] = "starting"
	found, err := p.gameProcess()
	if err != nil {
		status["error"], status["message"], status["phase"] = err.Error(), err.Error(), "error"
		return status
	}
	if !found {
		return status
	}
	status["message"] = "Palworld server is starting; waiting for RCON"
	if p.rconListening() {
		status["ready"], status["running"], status["rcon_ready"] = true, true, true
		status["phase"], status["message"] = "running", "Palworld server is running"
	}
	return status
}

func (p *Panel) dockerAction(action string) error {
	query := map[string]string{"start": "start", "stop": "stop?t=60", "restart": "restart?t=90"}[action]
	if query == "" {
		return errors.New("未知容器操作")
	}
	body, err := p.dockerRequest("POST", query)
	if err == nil {
		body.Close()
	}
	return err
}

func (p *Panel) dockerLogs(lines int) (string, error) {
	body, err := p.dockerRequest("GET", fmt.Sprintf("logs?tail=%d&stdout=1&stderr=1", lines))
	if err != nil {
		return "", err
	}
	defer body.Close()
	return decodeLogs(io.LimitReader(body, 8<<20))
}

// The Engine multiplexes stdout and stderr in non-TTY containers.
func decodeLogs(input io.Reader) (string, error) {
	var output strings.Builder
	var header [8]byte
	for {
		n, err := io.ReadFull(input, header[:])
		if n == 0 && err == io.EOF {
			break
		}
		if n < 8 || header[0] > 2 || header[1] != 0 || header[2] != 0 || header[3] != 0 {
			output.Write(header[:n])
			_, err = io.Copy(&output, input)
			return output.String(), err
		}
		size := binary.BigEndian.Uint32(header[4:])
		if _, err = io.CopyN(&output, input, int64(size)); err != nil {
			return "", err
		}
	}
	return output.String(), nil
}
