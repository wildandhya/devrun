package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// GlobalConfigPath returns the path to the user's global devrun.toml.
// Priority:
//  1. $DEVRUN_GLOBAL_CONFIG (if set)
//  2. $XDG_CONFIG_HOME/devrun/devrun.toml (if set)
//  3. ~/.config/devrun/devrun.toml
func GlobalConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("DEVRUN_GLOBAL_CONFIG")); p != "" {
		return filepath.Abs(p)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "devrun", DefaultConfigFile), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	return filepath.Join(home, ".config", "devrun", DefaultConfigFile), nil
}

// GlobalDefaultTemplate returns a starter global devrun.toml.
func GlobalDefaultTemplate() string {
	return `# Global devrun.toml — default settings inherited by all projects & used by 'devrun init'.
# Edit anytime with: devrun config -g

[project]
env_files = [".env", ".env.local"]
shutdown_timeout = "5s"
log_buffer_lines = 5000
shell = ["sh", "-c"]

[env]
LOG_LEVEL = "debug"

[processes.api]
description = "Backend API server"
group = "app"
command = "echo '{\"level\":\"info\",\"msg\":\"API listening on :8080\"}'; sleep 3600"
restart = "on_failure"

[processes.api.ready]
log_regex = "listening on :8080"

[processes.web]
description = "Frontend dev server"
group = "app"
command = "echo 'Ready in 200ms at http://localhost:3000'; sleep 3600"
depends_on = { api = "healthy" }
restart = "on_failure"

[processes.web.ready]
log_regex = "Ready in"
`
}

// EnsureGlobalConfig creates the global devrun.toml if it does not exist yet.
// Returns (path, created, err).
func EnsureGlobalConfig() (string, bool, error) {
	p, err := GlobalConfigPath()
	if err != nil {
		return "", false, err
	}
	if _, err := os.Stat(p); err == nil {
		return p, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", false, fmt.Errorf("creating config dir: %w", err)
	}
	if err := os.WriteFile(p, []byte(GlobalDefaultTemplate()), 0o644); err != nil {
		return "", false, fmt.Errorf("writing global config: %w", err)
	}
	return p, true, nil
}

// LoadGlobal loads the global devrun.toml if it exists.
// Returns (nil, nil) if the file does not exist.
func LoadGlobal() (*Config, error) {
	p, err := GlobalConfigPath()
	if err != nil {
		return nil, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading global config %s: %w", p, err)
	}

	var cfg Config
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		return nil, fmt.Errorf("parsing global config %s: %w", p, err)
	}
	cfg.ConfigPath = p
	cfg.BaseDir = filepath.Dir(p)
	return &cfg, nil
}

// ValidateGlobal parses and validates the global devrun.toml.
// Unlike project configs, a global config is allowed to have zero [processes.*]
// if the user only wants to share global [project] and [env] defaults.
func ValidateGlobal(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg Config
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return fmt.Errorf("unknown configuration keys in %s: %v", path, undecoded)
	}
	if len(cfg.Processes) > 0 {
		cfg.ConfigPath = path
		cfg.BaseDir = filepath.Dir(path)
		applyDefaults(&cfg)
		return Validate(&cfg)
	}
	return nil
}

var projectNameLineRe = regexp.MustCompile(`(?m)^(\s*name\s*=\s*).*$`)

// InitContent produces the starter devrun.toml content for `devrun init`.
// When useGlobal is true and a global devrun.toml exists, it uses the global
// config as the default template (injecting the current project name).
func InitContent(projectName string, useGlobal bool) (content string, source string, err error) {
	if projectName == "" {
		projectName = "my-project"
	}
	if useGlobal {
		gp, gerr := GlobalConfigPath()
		if gerr == nil {
			if raw, rerr := os.ReadFile(gp); rerr == nil {
				text := string(raw)
				if projectNameLineRe.MatchString(text) {
					text = projectNameLineRe.ReplaceAllString(text, fmt.Sprintf("${1}%q", projectName))
				} else if idx := strings.Index(text, "[project]"); idx >= 0 {
					endOfLine := idx + len("[project]")
					text = text[:endOfLine] + fmt.Sprintf("\nname = %q", projectName) + text[endOfLine:]
				} else {
					text = fmt.Sprintf("[project]\nname = %q\n\n%s", projectName, text)
				}
				return text, gp, nil
			}
		}
	}
	return DefaultTemplate(projectName), "built-in template", nil
}
