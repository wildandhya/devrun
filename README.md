# devrun

**`devrun`** is a fast, single-binary local process orchestrator written in Go — built as a modern, developer-friendly evolution of `process-compose`.

![devrun TUI Demo](./demo.png)

## Highlights

- **Clean `devrun.toml` Configuration** — Strongly-typed TOML (no YAML indentation traps), 5-layer `.env` precedence, `${VAR:-default}` expansion, and `devrun init` / `devrun validate`.
- **DAG Dependencies & Smart Probes** — `depends_on` with `started`, `healthy`, and `completed` conditions; readiness & liveness probes supporting `http`, `tcp`, `exec`, and **`log_regex`**.
- **Modern TUI (Bubble Tea + Lipgloss)** — Grouped process sidebar, live CPU/RAM Unicode sparklines, auto-detected listening ports, **Single / All-Logs / Split-Pane** views, real-time `/` regex search, `0`-`4` level filters, **JSON log pretty-printing**, **Startup Waterfall (`W`)**, and **Command Palette (`Ctrl+P`)**.
- **Zero-Orphan Process Hygiene** — Strict PGID isolation (`Setpgid: true`) with graceful `SIGTERM` → timeout → `SIGKILL` of the entire process tree.
- **File Watcher & Daemon Mode** — Debounced `fsnotify` auto-restart (`watch = [...]`), background daemon (`devrun up -d`), `devrun attach`, `devrun ps --json`, `devrun logs`, and `devrun timeline`.
- **Built-in Web Dashboard (`--web`)** — Embedded single-binary Web UI (`http://127.0.0.1:7777`) with live SSE logs, clickable detected localhost ports, interactive SVG Dependency Graph, and Startup Waterfall.
- **AI-Native MCP Server (`devrun mcp`)** — First-class Model Context Protocol server over stdio so coding agents can inspect processes, search logs, fetch recent errors, check startup timelines, and restart services.

## Installation

### Quick Install (`curl`)
```bash
curl -fsSL https://raw.githubusercontent.com/wildandhya/devrun/main/install.sh | sh
```
*(Installs to `~/.local/bin/devrun` by default. Override with `DEVRUN_INSTALL_DIR=/usr/local/bin` or pin a version with `DEVRUN_VERSION=v0.3.0`.)*

### With Go
```bash
go install github.com/wildandhya/devrun/cmd/devrun@latest
```

### From Local Source
```bash
make install
# or local binary only:
make build
./bin/devrun --version
```

## Quick Start

```bash
# 1. Generate a starter devrun.toml
devrun init

# 2. Validate config & inspect DAG startup order
devrun validate

# 3. Start with the interactive TUI (+ optional Web Dashboard)
devrun up --web
```

Or try the included demo configuration:
```bash
devrun up --web -f devrun.example.toml
```

## Example `devrun.toml`

```toml
[project]
name = "my-app"
env_files = [".env", ".env.local"]
shutdown_timeout = "5s"
# Set auto_start = false to keep all processes off by default until started manually (s / ▶ / devrun start)
# auto_start = false

[env]
LOG_LEVEL = "debug"

[processes.migrate]
group = "infra"
command = "go run ./cmd/migrate up"
restart = "no"

[processes.api]
group = "app"
command = "go run ./cmd/server"
depends_on = { migrate = "completed" }
restart = "on_failure"
watch = ["backend/**/*.go"]

[processes.api.ready]
http = "http://127.0.0.1:8080/healthz"

[processes.web]
group = "app"
command = "npm run dev"
dir = "./frontend"
depends_on = { api = "healthy" }
restart = "on_failure"

[processes.web.ready]
log_regex = "Local:\\s+http://localhost:\\d+"

[processes.storybook]
group = "tools"
command = "npm run storybook"
auto_start = false # stays stopped on `devrun up`; start anytime with `s` in TUI, `▶` in Web UI, or `devrun start storybook`
```

### Default-Off Processes (`auto_start`)

- Set `auto_start = false` under `[processes.<name>]` to keep a specific process stopped on `devrun up` until you start it manually (`s` in TUI, `▶` in Web UI, or `devrun start <name>`).
- Set `auto_start = false` under `[project]` to make **all** processes default-off, and selectively opt in with `auto_start = true` on individual processes.

### Global Config (`~/.config/devrun/devrun.toml`)

- Run `devrun config -g` to create and edit your global default config (auto-validated on save).
- `devrun init` automatically inherits from `~/.config/devrun/devrun.toml` when present (use `--no-global` for the built-in template).
- Running `devrun up` or `devrun validate` in a directory without a local `devrun.toml` automatically falls back to your global config.

## CLI Commands

| Command | Description |
|---|---|
| `devrun up` | Start processes with interactive TUI (`--no-tui`, `-d/--detach`, `--web`, `--web-port 7777`) |
| `devrun attach` | Attach the interactive TUI to a running background daemon |
| `devrun ls` (`list`) | List all currently running `devrun` instances on this machine (`--json`) |
| `devrun ps [--json]` | Show process status, PID, detected ports, CPU%, RAM, uptime, restarts |
| `devrun logs [proc]` | Fetch or stream logs (`--follow`, `-n/--tail`, `--level`, `--grep`, `--json`) |
| `devrun start <proc>` | Start a stopped process |
| `devrun stop <proc>` | Stop a running process |
| `devrun restart [proc]` | Restart a process (or `--all`) |
| `devrun timeline [--json]` | Display the startup waterfall timeline |
| `devrun down [--all]` | Gracefully stop the running daemon (`--all` stops every running instance) |
| `devrun mcp` | Run the MCP server over stdio for AI coding agents |
| `devrun config [-g]` | Edit project or global (`-g`) `devrun.toml` in `$EDITOR` with auto-validation (`edit`, `path`, `show`, `init`) |
| `devrun init [--force]` | Create a `devrun.toml` (inherits global `~/.config/devrun/devrun.toml` by default; pass `--no-global` for built-in template) |
| `devrun validate` | Validate `devrun.toml` and display resolved DAG order |

Global flag: `-f, --file <path>` (default: `devrun.toml`).

## TUI Keyboard Shortcuts

| Key | Action |
|---|---|
| `↑` / `↓` or `j` / `k` | Select process |
| `PgUp` / `PgDn` / `g` / `G` | Scroll logs / jump to top or bottom |
| `f` | Follow live log tail |
| `/` | Search / filter logs (substring or regex) |
| `0`–`4` | Filter log level (`ALL`, `DEBUG+`, `INFO+`, `WARN+`, `ERROR`) |
| `a` / `v` | Toggle All-Logs interleaved / Split-Pane 2-process view |
| `W` | Open Startup Waterfall Timeline modal |
| `p` / `t` / `w` | Toggle Pretty JSON / Timestamps / Line Wrap |
| `s` / `x` / `r` / `R` | Start / Stop / Restart / Restart All |
| `c` / `C` | Clear selected logs / Clear all logs |
| `Ctrl+P` | Open Command Palette |
| `?` | Show Help overlay |
| `q` / `Ctrl+C` | Graceful shutdown (or detach when using `devrun attach`) |

## MCP Integration (AI Coding Agents)

Add `devrun` to your MCP client configuration:

```json
{
  "mcpServers": {
    "devrun": {
      "command": "devrun",
      "args": ["mcp", "-f", "/absolute/path/to/devrun.toml"]
    }
  }
}
```

Exposed MCP tools: `list_processes`, `get_logs`, `get_recent_errors`, `start_process`, `stop_process`, `restart_process`, `get_startup_timeline`.
