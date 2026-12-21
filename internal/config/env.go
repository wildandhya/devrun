package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ParseEnvFile reads a dotenv-style file into a key-value map.
func ParseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	res := make(map[string]string)
	scanner := bufio.NewScanner(f)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 {
			return nil, fmt.Errorf("%s:%d: invalid env line %q", path, lineNum, line)
		}
		key := strings.TrimSpace(line[:eqIdx])
		val := strings.TrimSpace(line[eqIdx+1:])
		val = unquoteEnvValue(val)
		res[key] = val
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return res, nil
}

func unquoteEnvValue(val string) string {
	if len(val) >= 2 {
		if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
			quote := val[0]
			inner := val[1 : len(val)-1]
			if quote == '"' {
				inner = strings.ReplaceAll(inner, `\n`, "\n")
				inner = strings.ReplaceAll(inner, `\t`, "\t")
				inner = strings.ReplaceAll(inner, `\"`, `"`)
				inner = strings.ReplaceAll(inner, `\\`, `\`)
			}
			return inner
		}
	}
	// Strip unquoted inline comment preceded by whitespace.
	if idx := strings.Index(val, " #"); idx >= 0 {
		val = strings.TrimSpace(val[:idx])
	}
	return val
}

// ExpandVars expands ${VAR} and ${VAR:-default} references using lookup.
// Bare $VAR without braces is left untouched so shell scripts work naturally.
func ExpandVars(input string, lookup func(string) (string, bool)) string {
	var out strings.Builder
	out.Grow(len(input))

	for i := 0; i < len(input); {
		if i+1 < len(input) && input[i] == '$' && input[i+1] == '{' {
			end := strings.IndexByte(input[i+2:], '}')
			if end >= 0 {
				expr := input[i+2 : i+2+end]
				name := expr
				defVal := ""
				hasDef := false
				if idx := strings.Index(expr, ":-"); idx >= 0 {
					name = expr[:idx]
					defVal = expr[idx+2:]
					hasDef = true
				}
				if val, ok := lookup(name); ok && (val != "" || !hasDef) {
					out.WriteString(val)
				} else if hasDef {
					out.WriteString(defVal)
				}
				i += 2 + end + 1
				continue
			}
		}
		out.WriteByte(input[i])
		i++
	}
	return out.String()
}

// ResolveProcessEnv builds the final environment slice for a process.
// Precedence (lowest to highest):
//  1. OS environment
//  2. project.env_files
//  3. [env]
//  4. process.env_files
//  5. process.env
func ResolveProcessEnv(cfg *Config, proc *ProcessConfig) ([]string, error) {
	merged := make(map[string]string)
	for _, entry := range os.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			merged[k] = v
		}
	}

	lookup := func(key string) (string, bool) {
		v, ok := merged[key]
		return v, ok
	}

	loadFiles := func(files []string) error {
		for _, f := range files {
			p := f
			if !filepath.IsAbs(p) && cfg.BaseDir != "" {
				p = filepath.Join(cfg.BaseDir, p)
			}
			vals, err := ParseEnvFile(p)
			if err != nil {
				if os.IsNotExist(err) {
					// Optional .env.local style files are skipped if missing.
					continue
				}
				return fmt.Errorf("loading env file %s: %w", f, err)
			}
			for k, v := range vals {
				merged[k] = ExpandVars(v, lookup)
			}
		}
		return nil
	}

	if err := loadFiles(cfg.Project.EnvFiles); err != nil {
		return nil, err
	}
	for k, v := range cfg.Env {
		merged[k] = ExpandVars(v, lookup)
	}
	if err := loadFiles(proc.EnvFiles); err != nil {
		return nil, err
	}
	for k, v := range proc.Env {
		merged[k] = ExpandVars(v, lookup)
	}

	result := make([]string, 0, len(merged))
	for k, v := range merged {
		result = append(result, k+"="+v)
	}
	return result, nil
}
