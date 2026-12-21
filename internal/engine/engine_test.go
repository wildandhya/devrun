package engine

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wildandhya/devrun/internal/config"
)

func TestBuildDAGOrder(t *testing.T) {
	cfg := &config.Config{
		Processes: map[string]*config.ProcessConfig{
			"web":     {Name: "web", Command: "echo web", DependsOn: map[string]config.DepCondition{"api": config.DepHealthy}},
			"api":     {Name: "api", Command: "echo api", DependsOn: map[string]config.DepCondition{"db": config.DepHealthy, "migrate": config.DepCompleted}},
			"migrate": {Name: "migrate", Command: "echo mig", DependsOn: map[string]config.DepCondition{"db": config.DepHealthy}},
			"db":      {Name: "db", Command: "echo db"},
		},
	}

	dag, err := BuildDAG(cfg)
	if err != nil {
		t.Fatalf("BuildDAG failed: %v", err)
	}

	pos := make(map[string]int)
	for i, n := range dag.Order {
		pos[n] = i
	}
	if !(pos["db"] < pos["migrate"] && pos["migrate"] < pos["api"] && pos["api"] < pos["web"]) {
		t.Fatalf("unexpected topological order: %v", dag.Order)
	}
}

func TestParseJSONLogLine(t *testing.T) {
	raw := `{"level":"warn","msg":"slow query","duration_ms":420,"table":"users"}`
	entry := ParseLogLine("api", "stdout", raw, 1, time.Now())

	if !entry.IsJSON {
		t.Fatal("expected IsJSON=true")
	}
	if entry.Level != LevelWarn {
		t.Errorf("expected LevelWarn, got %v", entry.Level)
	}
	if entry.Message != "slow query" {
		t.Errorf("expected message 'slow query', got %q", entry.Message)
	}
	if len(entry.Fields) != 2 || entry.Fields[0].Key != "duration_ms" || entry.Fields[1].Key != "table" {
		t.Errorf("unexpected fields: %+v", entry.Fields)
	}

	// Pino numeric level (50 = error).
	pino := ParseLogLine("web", "stdout", `{"level":50,"msg":"boom"}`, 2, time.Now())
	if pino.Level != LevelError {
		t.Errorf("expected LevelError for pino level 50, got %v", pino.Level)
	}
}

func TestLogBufferRingWrap(t *testing.T) {
	buf := NewLogBuffer(3)
	for i := uint64(1); i <= 5; i++ {
		buf.Append(LogEntry{Seq: i, Message: strconv.FormatUint(i, 10)})
	}
	entries := buf.Entries()
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if entries[0].Seq != 3 || entries[1].Seq != 4 || entries[2].Seq != 5 {
		t.Fatalf("unexpected ring order: %+v", entries)
	}
}

func TestManagerDependsOnAndLogRegexProbe(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[project]
name = "engine-test"
shutdown_timeout = "2s"

[processes.init]
command = "echo init_done"
restart = "no"

[processes.server]
command = "echo 'SERVER READY'; sleep 10"
depends_on = { init = "completed" }
restart = "no"
[processes.server.ready]
log_regex = "SERVER READY"
timeout = "5s"

[processes.client]
command = "echo client_ok"
depends_on = { server = "healthy" }
restart = "no"
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	defer mgr.StopAll()

	mgr.StartAll()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap, _ := mgr.Snapshot("client")
		if snap.Status == StatusCompleted {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}

	t.Fatalf("client did not complete in time; snapshots: %+v", mgr.Snapshots())
}

func TestManagerKillsChildProcessGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	tomlContent := `
[project]
name = "pgid-test"
shutdown_timeout = "1s"

[processes.sleeper]
command = "sleep 60 & echo $! > ` + pidFile + `; wait"
restart = "no"
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	mgr.StartAll()

	// Wait for child.pid to appear.
	var childPID int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(pidFile); err == nil {
			s := strings.TrimSpace(string(b))
			if pid, err := strconv.Atoi(s); err == nil && pid > 0 {
				childPID = pid
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if childPID == 0 {
		mgr.StopAll()
		t.Fatal("child PID was not written")
	}

	mgr.StopAll()
	time.Sleep(150 * time.Millisecond)

	if err := syscall.Kill(childPID, 0); err == nil {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("orphan child process %d survived StopAll", childPID)
	}
}

func TestTimelineAndMatchGlob(t *testing.T) {
	if !matchGlob("backend/**/*.go", "backend/cmd/main.go") {
		t.Error("expected recursive glob match")
	}
	if matchGlob("backend/**/*.go", "frontend/app.ts") {
		t.Error("did not expect frontend match")
	}

	dir := t.TempDir()
	tomlContent := `
[project]
name = "timeline-test"

[processes.step1]
command = "echo one"
restart = "no"

[processes.step2]
command = "echo two"
depends_on = { step1 = "completed" }
restart = "no"
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.StopAll()
	mgr.StartAll()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s, _ := mgr.Snapshot("step2")
		if s.Status == StatusCompleted {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	tl := mgr.Timeline()
	if len(tl) != 2 || tl[0].Name != "step1" || tl[1].Name != "step2" {
		t.Fatalf("unexpected timeline: %+v", tl)
	}
}

func TestAutoStartDefaultOffAndManualStart(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[project]
name = "autostart-test"
auto_start = false

[processes.on]
command = "echo auto_on"
auto_start = true
restart = "no"

[processes.off]
command = "echo manual_only"
restart = "no"
`
	cfgPath := filepath.Join(dir, "devrun.toml")
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.StopAll()

	mgr.StartAll()

	// Wait for "on" to complete while "off" remains stopped.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		sOn, _ := mgr.Snapshot("on")
		if sOn.Status == StatusCompleted {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	sOn, _ := mgr.Snapshot("on")
	sOff, _ := mgr.Snapshot("off")
	if sOn.Status != StatusCompleted {
		t.Fatalf("expected 'on' to complete, got %s", sOn.Status)
	}
	if sOff.Status != StatusStopped {
		t.Fatalf("expected 'off' to remain stopped, got %s", sOff.Status)
	}

	// Manually start "off" and verify it runs to completion.
	if err := mgr.StartProcess("off"); err != nil {
		t.Fatalf("StartProcess(off) failed: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		sOff, _ = mgr.Snapshot("off")
		if sOff.Status == StatusCompleted {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected manually started 'off' to complete, got %s", sOff.Status)
}
