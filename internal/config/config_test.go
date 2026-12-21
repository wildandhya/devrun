package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadAndValidate(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte("APP_PORT=9090\nexport DB_HOST=\"127.0.0.1\"\n# comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tomlContent := `
[project]
name = "test-proj"
env_files = [".env", ".env.missing"]
shutdown_timeout = "3s"

[env]
API_URL = "http://${DB_HOST}:${APP_PORT}"
FALLBACK = "${UNSET_VAR:-default_val}"

[processes.db]
command = "echo db"
group = "infra"

[processes.api]
command = "echo api"
depends_on = { db = "started" }
restart = "on_failure"
[processes.api.ready]
log_regex = "listening on :\\d+"
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if cfg.Project.Name != "test-proj" {
		t.Errorf("expected project name test-proj, got %q", cfg.Project.Name)
	}
	if cfg.Project.ShutdownTimeout.Duration != 3*time.Second {
		t.Errorf("expected 3s shutdown timeout, got %v", cfg.Project.ShutdownTimeout.Duration)
	}

	envSlice, err := ResolveProcessEnv(cfg, cfg.Processes["api"])
	if err != nil {
		t.Fatalf("ResolveProcessEnv failed: %v", err)
	}
	envMap := make(map[string]string)
	for _, kv := range envSlice {
		k, v, _ := strings.Cut(kv, "=")
		envMap[k] = v
	}
	if envMap["API_URL"] != "http://127.0.0.1:9090" {
		t.Errorf("expected expanded API_URL, got %q", envMap["API_URL"])
	}
	if envMap["FALLBACK"] != "default_val" {
		t.Errorf("expected default_val, got %q", envMap["FALLBACK"])
	}
}

func TestValidateDetectsCycle(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[processes.a]
command = "echo a"
depends_on = { b = "started" }

[processes.b]
command = "echo b"
depends_on = { a = "started" }
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Load(cfgPath)
	if err == nil {
		t.Fatal("expected cycle detection error, got nil")
	}
	if !strings.Contains(err.Error(), "cycle") {
		t.Errorf("expected cycle error, got: %v", err)
	}
}

func TestGlobalConfigMergeAndInit(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "global-devrun.toml")
	globalContent := `
[project]
shutdown_timeout = "9s"
log_buffer_lines = 8000

[env]
GLOBAL_KEY = "from_global"
SHARED = "global_val"

[processes.web]
command = "echo web"
`
	if err := os.WriteFile(globalPath, []byte(globalContent), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVRUN_GLOBAL_CONFIG", globalPath)

	// 1. Test InitContent uses global config and injects project name.
	content, src, err := InitContent("awesome-app", true)
	if err != nil {
		t.Fatalf("InitContent failed: %v", err)
	}
	if src != globalPath {
		t.Errorf("expected source %s, got %s", globalPath, src)
	}
	if !strings.Contains(content, `name = "awesome-app"`) || !strings.Contains(content, "GLOBAL_KEY") {
		t.Errorf("expected injected project name and global content, got:\n%s", content)
	}

	// 2. Test Load merges global [project] & [env] defaults without overriding project values.
	projPath := filepath.Join(dir, "project-devrun.toml")
	projContent := `
[project]
name = "proj"

[env]
SHARED = "project_val"

[processes.api]
command = "echo api"
`
	if err := os.WriteFile(projPath, []byte(projContent), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(projPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Project.ShutdownTimeout.Duration != 9*time.Second {
		t.Errorf("expected inherited 9s shutdown_timeout, got %v", cfg.Project.ShutdownTimeout.Duration)
	}
	if cfg.Project.LogBufferLines != 8000 {
		t.Errorf("expected inherited 8000 log_buffer_lines, got %d", cfg.Project.LogBufferLines)
	}
	if cfg.Env["GLOBAL_KEY"] != "from_global" {
		t.Errorf("expected GLOBAL_KEY=from_global, got %q", cfg.Env["GLOBAL_KEY"])
	}
	if cfg.Env["SHARED"] != "project_val" {
		t.Errorf("expected project override SHARED=project_val, got %q", cfg.Env["SHARED"])
	}
}

func TestLoadWithFallback(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "global.toml")
	if err := os.WriteFile(globalPath, []byte(GlobalDefaultTemplate()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEVRUN_GLOBAL_CONFIG", globalPath)

	missing := filepath.Join(dir, "devrun.toml")
	cfg, isGlobal, err := LoadWithFallback(missing, true)
	if err != nil {
		t.Fatalf("LoadWithFallback failed: %v", err)
	}
	if !isGlobal {
		t.Error("expected isGlobal=true")
	}
	if len(cfg.Processes) == 0 {
		t.Error("expected processes from global fallback")
	}
}
