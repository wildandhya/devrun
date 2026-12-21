package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wildandhya/devrun/internal/config"
	"github.com/wildandhya/devrun/internal/engine"
)

func TestWebDashboardEndpoints(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[project]
name = "web-test"

[processes.db]
command = "echo db"

[processes.api]
command = "echo api"
depends_on = { db = "started" }
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := engine.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.StopAll()

	srv := NewServer(mgr, "127.0.0.1:0", "0.3.0")
	h := srv.Handler()

	// Embedded index.html
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DEVRUN") {
		t.Fatalf("expected embedded index.html, got status=%d", rec.Code)
	}

	// /api/dag
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dag", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/dag, got %d", rec.Code)
	}
	var dag dagResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &dag); err != nil {
		t.Fatalf("invalid dag JSON: %v", err)
	}
	if len(dag.Nodes) != 2 || len(dag.Edges) != 1 || dag.Edges[0].From != "db" || dag.Edges[0].To != "api" {
		t.Fatalf("unexpected dag response: %+v", dag)
	}

	// /api/info
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/info", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "web-test") {
		t.Fatalf("unexpected /api/info response: %d %s", rec.Code, rec.Body.String())
	}
}
