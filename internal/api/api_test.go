package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wildandhya/devrun/internal/config"
	"github.com/wildandhya/devrun/internal/engine"
)

func TestServerClientRoundTrip(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[project]
name = "api-test"
shutdown_timeout = "1s"

[processes.echoer]
command = "echo '{\"level\":\"info\",\"msg\":\"hello api\"}'; sleep 10"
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
	mgr, err := engine.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.StopAll()

	sock := filepath.Join(dir, "test.sock")
	srv := NewServer(mgr, sock, "test", nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	mgr.StartAll()

	client := NewClient(sock)
	info, err := client.Info()
	if err != nil {
		t.Fatalf("Info failed: %v", err)
	}
	if info.Project != "api-test" {
		t.Errorf("expected project api-test, got %q", info.Project)
	}

	// Wait for log entry to appear.
	deadline := time.Now().Add(3 * time.Second)
	var logs []engine.LogEntry
	for time.Now().Before(deadline) {
		logs, err = client.Logs(LogsQuery{Process: "echoer", Grep: "hello"})
		if err == nil && len(logs) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(logs) == 0 {
		t.Fatalf("expected logs matching 'hello', got none")
	}

	tl, err := client.Timeline()
	if err != nil || len(tl) != 1 {
		t.Fatalf("Timeline failed: %v (%+v)", err, tl)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	evCh, err := client.StreamEvents(ctx)
	if err != nil {
		t.Fatalf("StreamEvents failed: %v", err)
	}
	if err := client.StopProcess("echoer"); err != nil {
		t.Fatalf("StopProcess failed: %v", err)
	}
	select {
	case ev := <-evCh:
		if ev.Process != "echoer" {
			t.Logf("received event for %s", ev.Process)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for SSE event")
	}
}
