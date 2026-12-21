package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

const DefaultConfigFile = "devrun.toml"

// LoadWithFallback loads path if it exists. If path is the default ("devrun.toml")
// and does not exist in the current directory, it falls back to the global
// ~/.config/devrun/devrun.toml (running processes relative to the current directory).
func LoadWithFallback(path string, allowGlobalFallback bool) (*Config, bool, error) {
	if _, err := os.Stat(path); err == nil {
		cfg, loadErr := Load(path)
		return cfg, false, loadErr
	} else if !os.IsNotExist(err) {
		return nil, false, fmt.Errorf("reading %s: %w", path, err)
	}

	if allowGlobalFallback {
		gp, gerr := GlobalConfigPath()
		if gerr == nil {
			if _, serr := os.Stat(gp); serr == nil {
				data, rerr := os.ReadFile(gp)
				if rerr != nil {
					return nil, true, fmt.Errorf("reading global config %s: %w", gp, rerr)
				}
				var cfg Config
				md, derr := toml.Decode(string(data), &cfg)
				if derr != nil {
					return nil, true, fmt.Errorf("parsing global config %s: %w", gp, derr)
				}
				if undecoded := md.Undecoded(); len(undecoded) > 0 {
					return nil, true, fmt.Errorf("unknown configuration keys in %s: %v", gp, undecoded)
				}
				cwd, _ := os.Getwd()
				cfg.ConfigPath = gp
				cfg.BaseDir = cwd
				if cfg.Project.Name == "" && cwd != "" {
					cfg.Project.Name = filepath.Base(cwd)
				}
				applyDefaults(&cfg)
				if verr := Validate(&cfg); verr != nil {
					return nil, true, verr
				}
				return &cfg, true, nil
			}
		}
		return nil, false, fmt.Errorf("%s not found in current directory (and no global config found).\nRun 'devrun init' to create one here, or 'devrun config -g' to set up a global default", path)
	}

	return nil, false, fmt.Errorf("reading %s: file not found", path)
}

// Load reads, normalizes, and validates a devrun.toml configuration file.
func Load(path string) (*Config, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving config path: %w", err)
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	var cfg Config
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("unknown configuration keys in %s: %v", path, undecoded)
	}

	cfg.ConfigPath = absPath
	cfg.BaseDir = filepath.Dir(absPath)

	// Merge optional global defaults (~/.config/devrun/devrun.toml) beneath project settings.
	if globalCfg, gerr := LoadGlobal(); gerr == nil && globalCfg != nil && globalCfg.ConfigPath != absPath {
		mergeGlobalDefaults(&cfg, globalCfg)
	}

	applyDefaults(&cfg)

	if err := Validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func mergeGlobalDefaults(dst, global *Config) {
	if dst.Project.ShutdownTimeout.Duration == 0 && global.Project.ShutdownTimeout.Duration > 0 {
		dst.Project.ShutdownTimeout = global.Project.ShutdownTimeout
	}
	if dst.Project.LogBufferLines <= 0 && global.Project.LogBufferLines > 0 {
		dst.Project.LogBufferLines = global.Project.LogBufferLines
	}
	if len(dst.Project.Shell) == 0 && len(global.Project.Shell) > 0 {
		dst.Project.Shell = append([]string(nil), global.Project.Shell...)
	}
	if len(dst.Project.EnvFiles) == 0 && len(global.Project.EnvFiles) > 0 {
		dst.Project.EnvFiles = append([]string(nil), global.Project.EnvFiles...)
	}
	if dst.Project.AutoStart == nil && global.Project.AutoStart != nil {
		v := *global.Project.AutoStart
		dst.Project.AutoStart = &v
	}
	if len(global.Env) > 0 {
		if dst.Env == nil {
			dst.Env = make(map[string]string, len(global.Env))
		}
		for k, v := range global.Env {
			if _, exists := dst.Env[k]; !exists {
				dst.Env[k] = v
			}
		}
	}
}

func applyDefaults(cfg *Config) {
	if cfg.Project.Name == "" {
		cfg.Project.Name = filepath.Base(cfg.BaseDir)
	}
	if cfg.Project.ShutdownTimeout.Duration == 0 {
		cfg.Project.ShutdownTimeout.Duration = 5 * time.Second
	}
	if cfg.Project.LogBufferLines <= 0 {
		cfg.Project.LogBufferLines = 5000
	}
	if len(cfg.Project.Shell) == 0 {
		cfg.Project.Shell = []string{"sh", "-c"}
	}

	for name, proc := range cfg.Processes {
		proc.Name = name
		if proc.Restart == "" {
			proc.Restart = RestartNo
		}
		if proc.Backoff.Duration == 0 {
			proc.Backoff.Duration = 1 * time.Second
		}
		if proc.Group == "" {
			proc.Group = "default"
		}
		if proc.Dir != "" && !filepath.IsAbs(proc.Dir) {
			proc.Dir = filepath.Join(cfg.BaseDir, proc.Dir)
		} else if proc.Dir == "" {
			proc.Dir = cfg.BaseDir
		}
		applyProbeDefaults(proc.Ready)
		applyProbeDefaults(proc.Liveness)
	}
}

func applyProbeDefaults(p *ProbeConfig) {
	if p == nil {
		return
	}
	if p.Interval.Duration == 0 {
		p.Interval.Duration = 1 * time.Second
	}
	if p.Timeout.Duration == 0 {
		p.Timeout.Duration = 3 * time.Second
	}
	if p.Retries <= 0 {
		p.Retries = 30
	}
}

// DefaultTemplate returns a starter devrun.toml for `devrun init`.
func DefaultTemplate(projectName string) string {
	if projectName == "" {
		projectName = "my-project"
	}
	return fmt.Sprintf(`# devrun configuration — https://github.com/wildandhya/devrun
[project]
name = %q
env_files = [".env", ".env.local"]
shutdown_timeout = "5s"
log_buffer_lines = 5000

[env]
LOG_LEVEL = "debug"

[processes.setup]
description = "One-shot setup or migration task"
group = "infra"
command = "echo '{\"level\":\"info\",\"msg\":\"setup complete\",\"duration\":\"120ms\"}'"
restart = "no"

[processes.api]
description = "Backend API server"
group = "app"
command = "sh -c 'echo \"{\\\"level\\\":\\\"info\\\",\\\"msg\\\":\\\"API listening on :8080\\\"}\"; while true; do sleep 3; echo \"{\\\"level\\\":\\\"debug\\\",\\\"msg\\\":\\\"heartbeat\\\",\\\"service\\\":\\\"api\\\"}\"; done'"
depends_on = { setup = "completed" }
restart = "on_failure"

[processes.api.ready]
log_regex = "listening on :8080"

[processes.web]
description = "Frontend dev server"
group = "app"
command = "sh -c 'echo \"Ready in 250ms at http://localhost:3000\"; while true; do sleep 4; echo \"[web] HMR connected\"; done'"
depends_on = { api = "healthy" }
restart = "on_failure"

[processes.web.ready]
log_regex = "Ready in"
`, projectName)
}
