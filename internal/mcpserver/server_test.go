package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wildandhya/devrun/internal/api"
	"github.com/wildandhya/devrun/internal/config"
	"github.com/wildandhya/devrun/internal/engine"
)

func TestMCPServerTools(t *testing.T) {
	dir := t.TempDir()
	tomlContent := `
[project]
name = "mcp-test"
shutdown_timeout = "1s"

[processes.svc]
command = "echo '{\"level\":\"error\",\"msg\":\"db connection refused\"}'; sleep 10"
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

	sock := filepath.Join(dir, "mcp.sock")
	apiSrv := api.NewServer(mgr, sock, "0.3.0", nil)
	if err := apiSrv.Start(); err != nil {
		t.Fatal(err)
	}
	defer apiSrv.Close()

	mgr.StartAll()
	time.Sleep(200 * time.Millisecond)

	apiClient := api.NewClient(sock)
	srv := NewServer(apiClient, "0.3.0")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	srvSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect failed: %v", err)
	}
	defer srvSession.Close()

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := mcpClient.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect failed: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(tools.Tools) != 7 {
		t.Fatalf("expected 7 MCP tools, got %d", len(tools.Tools))
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_processes"})
	if err != nil {
		t.Fatalf("list_processes failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatal("expected non-empty content from list_processes")
	}
	txt, ok := res.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(txt.Text, `"name": "svc"`) {
		t.Fatalf("unexpected list_processes output: %+v", res.Content)
	}

	errRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_recent_errors"})
	if err != nil {
		t.Fatalf("get_recent_errors failed: %v", err)
	}
	errTxt, ok := errRes.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(errTxt.Text, "db connection refused") {
		t.Fatalf("expected error log in get_recent_errors, got: %+v", errRes.Content)
	}
}
