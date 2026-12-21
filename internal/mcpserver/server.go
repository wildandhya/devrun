package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wildandhya/devrun/internal/api"
	"github.com/wildandhya/devrun/internal/engine"
)

// NewServer creates an MCP server exposing devrun process orchestration tools
// backed by the given Control API client.
func NewServer(client *api.Client, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "devrun",
		Version: version,
	}, nil)

	registerTools(server, client)
	return server
}

// RunStdio runs the MCP server over standard input/output.
func RunStdio(ctx context.Context, client *api.Client, version string) error {
	srv := NewServer(client, version)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

type emptyArgs struct{}

type getLogsArgs struct {
	Process string `json:"process,omitempty" jsonschema:"Optional process name; omit for all processes"`
	Tail    int    `json:"tail,omitempty" jsonschema:"Max number of recent lines to return (default 100)"`
	Level   string `json:"level,omitempty" jsonschema:"Minimum log level: debug, info, warn, or error"`
	Grep    string `json:"grep,omitempty" jsonschema:"Substring or regex pattern to filter log lines"`
}

type recentErrorsArgs struct {
	Tail int `json:"tail,omitempty" jsonschema:"Max number of recent warning/error log lines (default 50)"`
}

type procNameArgs struct {
	Name string `json:"name" jsonschema:"Name of the process (or 'all' for restart_process)"`
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(b)},
		},
	}, nil, nil
}

func registerTools(server *mcp.Server, client *api.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_processes",
		Description: "List all managed devrun processes with their live status, PID, detected listening ports, CPU%, memory, uptime, restarts, and exit codes.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyArgs) (*mcp.CallToolResult, any, error) {
		snaps, err := client.Processes()
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(snaps)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_logs",
		Description: "Retrieve recent log lines from a specific devrun process or all processes, with optional tail count, minimum level, and regex/substring grep filter.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args getLogsArgs) (*mcp.CallToolResult, any, error) {
		tail := args.Tail
		if tail <= 0 {
			tail = 100
		}
		entries, err := client.Logs(api.LogsQuery{
			Process: args.Process,
			Tail:    tail,
			Level:   args.Level,
			Grep:    args.Grep,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(entries)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_recent_errors",
		Description: "Return failed/crashing processes and recent WARN/ERROR log lines across the project for quick root-cause debugging.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args recentErrorsArgs) (*mcp.CallToolResult, any, error) {
		tail := args.Tail
		if tail <= 0 {
			tail = 50
		}
		snaps, err := client.Processes()
		if err != nil {
			return nil, nil, err
		}
		var failed []engine.ProcessSnapshot
		for _, s := range snaps {
			if s.Status == engine.StatusFailed || s.LastError != "" {
				failed = append(failed, s)
			}
		}
		errLogs, err := client.Logs(api.LogsQuery{
			Level: "warn",
			Tail:  tail,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{
			"failed_processes": failed,
			"recent_errors":    errLogs,
		})
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "start_process",
		Description: "Start a stopped process by name.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args procNameArgs) (*mcp.CallToolResult, any, error) {
		if args.Name == "" {
			return nil, nil, fmt.Errorf("process name is required")
		}
		if err := client.StartProcess(args.Name); err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]string{"status": "starting", "process": args.Name})
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "stop_process",
		Description: "Gracefully stop a running process and its child process group by name.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args procNameArgs) (*mcp.CallToolResult, any, error) {
		if args.Name == "" {
			return nil, nil, fmt.Errorf("process name is required")
		}
		if err := client.StopProcess(args.Name); err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]string{"status": "stopped", "process": args.Name})
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "restart_process",
		Description: "Restart a specific process by name, or pass 'all' to restart all enabled processes.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args procNameArgs) (*mcp.CallToolResult, any, error) {
		if args.Name == "" {
			return nil, nil, fmt.Errorf("process name is required")
		}
		if args.Name == "all" {
			if err := client.RestartAll(); err != nil {
				return nil, nil, err
			}
			return jsonResult(map[string]string{"status": "restarting_all"})
		}
		if err := client.RestartProcess(args.Name); err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]string{"status": "restarted", "process": args.Name})
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_startup_timeline",
		Description: "Return the startup waterfall timeline showing dependency wait and startup/readiness probe duration per process.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyArgs) (*mcp.CallToolResult, any, error) {
		tl, err := client.Timeline()
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(tl)
	})
}
