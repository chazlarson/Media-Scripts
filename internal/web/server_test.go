package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chazlarson/media-scripts/internal/config"
	"github.com/chazlarson/media-scripts/internal/runner"
	"github.com/chazlarson/media-scripts/internal/scripts"
)

func TestWebServerAPI(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	loadRes, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	reg := runner.NewRegistry()
	scripts.RegisterAll(reg)
	mgr := runner.NewManager(reg)
	srv := NewServer("2.0.0-test", cfgPath, loadRes, mgr)
	h := srv.Handler()

	// GET / returns index.html
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Media Scripts") {
		t.Fatalf("GET /: status=%d", rec.Code)
	}

	// GET /api/scripts returns all 37 scripts
	req = httptest.NewRequest(http.MethodGet, "/api/scripts", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/scripts: status=%d", rec.Code)
	}
	var scResp struct {
		Scripts []runner.ScriptDef `json:"scripts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &scResp); err != nil {
		t.Fatalf("unmarshal scripts: %v", err)
	}
	if len(scResp.Scripts) != 37 {
		t.Errorf("expected 37 scripts, got %d", len(scResp.Scripts))
	}

	// POST /api/config/import-legacy migrates config.template.yaml
	legacyBytes, err := os.ReadFile(filepath.Join("..", "..", "config.template.yaml"))
	if err != nil {
		t.Fatalf("read template: %v", err)
	}
	payload, _ := json.Marshal(map[string]any{"yaml": string(legacyBytes), "apply": true})
	req = httptest.NewRequest(http.MethodPost, "/api/config/import-legacy", bytes.NewReader(payload))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/config/import-legacy: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected migrated config to be saved at %s: %v", cfgPath, err)
	}
}
