package main

import (
	"math"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Tensyd/palworld-server-panel/internal/gameini"
	"github.com/Tensyd/palworld-server-panel/internal/panel"
)

func TestEmbeddedUI(t *testing.T) {
	t.Setenv("PANEL_ASSET_VERSION", "test")
	handler, err := panel.New(assets).Handler()
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]string{"/": "/static/app.js?v=test", "/static/app.js": "function switchTab(", "/static/app.css": "{"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing embedded asset %s", target)
		}
	}
}

// A field should pass both the browser's own constraints and Go's validation
// with its default value. This previously broke on DropItemAliveMaxHours.
func TestConfigurationDefaults(t *testing.T) {
	raw, err := assets.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(raw)
	_, defaults, _ := strings.Cut(js, "const configDefaults = {")
	defaults, _, _ = strings.Cut(defaults, "\n};")
	values := map[string]any{}
	for _, m := range regexp.MustCompile(`(?m)^\s*(\w+):\s*"([^"]*)",\s*$`).FindAllStringSubmatch(defaults, -1) {
		values[m[1]] = m[2]
	}
	// A default missing from the form (or vice versa) is otherwise silent.
	controls := regexp.MustCompile(`(?m)^\s*\["(\w+)",\s*"[^"]*",\s*"(?:number|text|password|bool|select|platforms)"`)
	seen := make(map[string]bool)
	for _, match := range controls.FindAllStringSubmatch(js, -1) {
		key := match[1]
		if _, ok := values[key]; !ok || seen[key] {
			t.Errorf("missing default or repeated field: %s", key)
		}
		seen[key] = true
	}
	for key := range values {
		if !seen[key] {
			t.Errorf("missing configuration field: %s", key)
		}
	}
	doc, _ := gameini.Parse("")
	if _, err = doc.Apply(values); err != nil {
		t.Error(err)
	}
	field := regexp.MustCompile(`\["(\w+)",\s*"[^"]*",\s*"number",\s*\{([^}]*)\}\]`)
	option := regexp.MustCompile(`\b(min|max|step):\s*"?(-?[0-9.]+)`)
	parsed := 0
	for _, m := range field.FindAllStringSubmatch(js, -1) {
		raw, ok := values[m[1]].(string)
		if !ok || raw == "" {
			continue
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			t.Error(m[1], err)
			continue
		}
		parsed++
		opts := map[string]float64{"max": math.Inf(1)}
		for _, v := range option.FindAllStringSubmatch(m[2], -1) {
			opts[v[1]], _ = strconv.ParseFloat(v[2], 64)
		}
		if value < opts["min"] || value > opts["max"] {
			t.Errorf("%s=%s outside input range", m[1], raw)
		}
		if step := opts["step"]; step > 0 {
			n := (value - opts["min"]) / step
			if math.Abs(n-math.Round(n)) > 1e-6 {
				t.Errorf("%s=%s mismatched step %g", m[1], raw, step)
			}
		}
	}
	if parsed < 40 || values["DropItemAliveMaxHours"] == nil {
		t.Fatal("configuration schema not found")
	}
}

func TestBrowserContracts(t *testing.T) {
	raw, err := assets.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(raw)
	for _, s := range []string{"canvas.width / dpr", "error.payload = data", "error.status = response.status", `setAttribute("role", "tablist")`, `panel.setAttribute("role", "tabpanel")`, "aria-controls", "aria-selected", "button.tabIndex = active ? 0 : -1", "ArrowRight", "ArrowLeft", "Home", "End"} {
		if !strings.Contains(js, s) {
			t.Errorf("missing %s", s)
		}
	}
	if strings.Contains(js, "rect.width || canvas.width ||") {
		t.Fatal("canvas size compounds on each hidden refresh")
	}
	for start, end := range map[string]string{"async function pollUpdateProgress(": "\nconst installStepLabels", "async function pollInstallProgress(": "\nfunction modTypeLabel"} {
		_, poll, _ := strings.Cut(js, start)
		poll, _, _ = strings.Cut(poll, end)
		if !strings.Contains(poll, "state.progressToken === token") || strings.Count(poll, "if (!mine()) return;") < 2 || !strings.Contains(poll, "if (mine()) finishProgressDialog(") {
			t.Errorf("unscoped progress dialog: %s", start)
		}
	}
}
