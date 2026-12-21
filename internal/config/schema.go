package config

import (
	"fmt"
	"time"
)

// Duration is a TOML-unmarshalable wrapper around time.Duration.
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", string(text), err)
	}
	d.Duration = parsed
	return nil
}

func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.Duration.String()), nil
}

// RestartPolicy controls whether a process restarts after exiting.
type RestartPolicy string

const (
	RestartNo        RestartPolicy = "no"
	RestartOnFailure RestartPolicy = "on_failure"
	RestartAlways    RestartPolicy = "always"
)

// DepCondition specifies when a dependency is considered satisfied.
type DepCondition string

const (
	DepStarted   DepCondition = "started"
	DepHealthy   DepCondition = "healthy"
	DepCompleted DepCondition = "completed"
)

// Config is the root structure of devrun.toml.
type Config struct {
	Project   ProjectConfig             `toml:"project"`
	Env       map[string]string         `toml:"env"`
	Processes map[string]*ProcessConfig `toml:"processes"`

	// BaseDir is the directory containing the loaded config file.
	BaseDir string `toml:"-"`
	// ConfigPath is the absolute path to the loaded config file.
	ConfigPath string `toml:"-"`
}

// ProjectConfig holds global project settings.
type ProjectConfig struct {
	Name            string   `toml:"name"`
	EnvFiles        []string `toml:"env_files"`
	ShutdownTimeout Duration `toml:"shutdown_timeout"`
	LogBufferLines  int      `toml:"log_buffer_lines"`
	Shell           []string `toml:"shell"`
	AutoStart       *bool    `toml:"auto_start"`
}

// ProcessConfig defines a single managed process.
type ProcessConfig struct {
	Name            string                  `toml:"-"`
	Command         string                  `toml:"command"`
	Dir             string                  `toml:"dir"`
	Group           string                  `toml:"group"`
	Description     string                  `toml:"description"`
	Env             map[string]string       `toml:"env"`
	EnvFiles        []string                `toml:"env_files"`
	DependsOn       map[string]DepCondition `toml:"depends_on"`
	Restart         RestartPolicy           `toml:"restart"`
	Backoff         Duration                `toml:"backoff"`
	MaxRestarts     int                     `toml:"max_restarts"`
	AutoStart       *bool                   `toml:"auto_start"`
	Disabled        bool                    `toml:"disabled"`
	Ready           *ProbeConfig            `toml:"ready"`
	Liveness        *ProbeConfig            `toml:"liveness"`
	Watch           []string                `toml:"watch"`
	ShutdownSignal  string                  `toml:"shutdown_signal"`
	ShutdownTimeout Duration                `toml:"shutdown_timeout"`
}

// ProbeConfig defines readiness or liveness check parameters.
type ProbeConfig struct {
	HTTP         string   `toml:"http"`
	TCP          string   `toml:"tcp"`
	Exec         string   `toml:"exec"`
	LogRegex     string   `toml:"log_regex"`
	Interval     Duration `toml:"interval"`
	Timeout      Duration `toml:"timeout"`
	InitialDelay Duration `toml:"initial_delay"`
	Retries      int      `toml:"retries"`
}

// EffectiveShutdownTimeout returns the process-specific or project-level shutdown timeout.
func (c *Config) EffectiveShutdownTimeout(p *ProcessConfig) time.Duration {
	if p != nil && p.ShutdownTimeout.Duration > 0 {
		return p.ShutdownTimeout.Duration
	}
	if c.Project.ShutdownTimeout.Duration > 0 {
		return c.Project.ShutdownTimeout.Duration
	}
	return 5 * time.Second
}

// ShouldAutoStart reports whether p should start automatically on `devrun up`.
// Precedence: disabled -> false, process.auto_start -> project.auto_start -> true.
func (c *Config) ShouldAutoStart(p *ProcessConfig) bool {
	if p == nil || p.Disabled {
		return false
	}
	if p.AutoStart != nil {
		return *p.AutoStart
	}
	if c.Project.AutoStart != nil {
		return *c.Project.AutoStart
	}
	return true
}
