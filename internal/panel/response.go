package panel

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
)

type conflict string

func (e conflict) Error() string { return string(e) }

type validationError string

func (e validationError) Error() string { return string(e) }
func invalid(message string) error      { return validationError(message) }

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var badInput validationError
	var blocked conflict
	var oversized *http.MaxBytesError
	switch {
	case errors.Is(err, errBusy), errors.As(err, &blocked):
		code = http.StatusConflict
	case errors.As(err, &oversized):
		code = http.StatusRequestEntityTooLarge
	case errors.As(err, &badInput):
		code = http.StatusBadRequest
	}
	reply(w, code, object{"success": false, "message": err.Error()})
}

func clientIP(r *http.Request) string {
	if forwarded, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); forwarded != "" {
		return strings.TrimSpace(forwarded)
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func parameter(r *http.Request, key string) int {
	n, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil {
		return 80
	}
	return min(300, max(1, n))
}

func input(w http.ResponseWriter, r *http.Request) (object, error) {
	var data object
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if decoder.Decode(&data) != nil || data == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, invalid("请求需要一个 JSON 对象")
	}
	return data, nil
}

// Save and MOD mutations share one lock and audit trail. Return only after
// releasing the lock, so a subsequent browser action can start immediately.
func (p *Panel) mutate(w http.ResponseWriter, r *http.Request, action, message string, details object, run func() (object, error)) {
	lock, err := p.acquire(action)
	var data object
	if err == nil {
		func() { defer lock.Close(); data, err = run() }()
	}
	if err != nil {
		details["message"] = err.Error()
	}
	p.audit(clientIP(r), action, err == nil, details)
	if err != nil {
		fail(w, err)
		return
	}
	data["success"] = true
	if message != "" {
		data["message"] = message
	}
	reply(w, 200, data)
}
