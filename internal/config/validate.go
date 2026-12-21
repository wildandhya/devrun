package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Validate checks configuration integrity including process rules, probes, and DAG acyclicity.
func Validate(cfg *Config) error {
	if len(cfg.Processes) == 0 {
		return fmt.Errorf("config has no [processes.*] defined")
	}

	var errs []string
	names := make([]string, 0, len(cfg.Processes))
	for name := range cfg.Processes {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		proc := cfg.Processes[name]
		if strings.TrimSpace(proc.Command) == "" {
			errs = append(errs, fmt.Sprintf("process %q: command is required", name))
		}

		switch proc.Restart {
		case RestartNo, RestartOnFailure, RestartAlways:
		default:
			errs = append(errs, fmt.Sprintf("process %q: invalid restart policy %q (must be no, on_failure, or always)", name, proc.Restart))
		}

		for dep, cond := range proc.DependsOn {
			if dep == name {
				errs = append(errs, fmt.Sprintf("process %q: cannot depend on itself", name))
				continue
			}
			if _, ok := cfg.Processes[dep]; !ok {
				errs = append(errs, fmt.Sprintf("process %q: depends on unknown process %q", name, dep))
				continue
			}
			switch cond {
			case DepStarted, DepHealthy, DepCompleted:
			default:
				errs = append(errs, fmt.Sprintf("process %q: invalid depends_on condition %q for %q (must be started, healthy, or completed)", name, cond, dep))
			}
		}

		if err := validateProbe(name, "ready", proc.Ready); err != nil {
			errs = append(errs, err.Error())
		}
		if err := validateProbe(name, "liveness", proc.Liveness); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("invalid configuration:\n  - %s", strings.Join(errs, "\n  - "))
	}

	// Verify dependency graph has no cycles.
	if err := checkAcyclic(cfg); err != nil {
		return err
	}
	return nil
}

func validateProbe(procName, kind string, p *ProbeConfig) error {
	if p == nil {
		return nil
	}
	count := 0
	if p.HTTP != "" {
		count++
	}
	if p.TCP != "" {
		count++
	}
	if p.Exec != "" {
		count++
	}
	if p.LogRegex != "" {
		count++
		if _, err := regexp.Compile(p.LogRegex); err != nil {
			return fmt.Errorf("process %q: invalid %s.log_regex %q: %w", procName, kind, p.LogRegex, err)
		}
	}
	if count == 0 {
		return fmt.Errorf("process %q: %s probe must specify one of http, tcp, exec, or log_regex", procName, kind)
	}
	if count > 1 {
		return fmt.Errorf("process %q: %s probe must specify only one of http, tcp, exec, or log_regex", procName, kind)
	}
	return nil
}

func checkAcyclic(cfg *Config) error {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(cfg.Processes))
	var path []string

	var dfs func(name string) error
	dfs = func(name string) error {
		state[name] = visiting
		path = append(path, name)

		deps := make([]string, 0, len(cfg.Processes[name].DependsOn))
		for d := range cfg.Processes[name].DependsOn {
			deps = append(deps, d)
		}
		sort.Strings(deps)

		for _, dep := range deps {
			switch state[dep] {
			case visiting:
				cycleStart := 0
				for i, n := range path {
					if n == dep {
						cycleStart = i
						break
					}
				}
				cycle := append(append([]string{}, path[cycleStart:]...), dep)
				return fmt.Errorf("dependency cycle detected: %s", strings.Join(cycle, " -> "))
			case unvisited:
				if err := dfs(dep); err != nil {
					return err
				}
			}
		}

		path = path[:len(path)-1]
		state[name] = visited
		return nil
	}

	names := make([]string, 0, len(cfg.Processes))
	for name := range cfg.Processes {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if state[name] == unvisited {
			if err := dfs(name); err != nil {
				return err
			}
		}
	}
	return nil
}
