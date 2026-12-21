package engine

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

var defaultIgnoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	".devrun":      true,
	"bin":          true,
	"dist":         true,
	"build":        true,
	".next":        true,
	"__pycache__":  true,
}

type watchTarget struct {
	process  string
	baseDir  string
	patterns []string
}

// Watcher monitors configured watch paths and triggers debounced process restarts.
type Watcher struct {
	mgr      *Manager
	debounce time.Duration
}

// NewWatcher creates a file watcher bound to mgr.
func NewWatcher(mgr *Manager, debounce time.Duration) *Watcher {
	if debounce <= 0 {
		debounce = 300 * time.Millisecond
	}
	return &Watcher{mgr: mgr, debounce: debounce}
}

// Run watches all process watch globs until ctx is canceled.
func (w *Watcher) Run(ctx context.Context) {
	var targets []watchTarget
	roots := make(map[string]struct{})

	for name, pcfg := range w.mgr.cfg.Processes {
		if pcfg.Disabled || len(pcfg.Watch) == 0 {
			continue
		}
		base := w.mgr.cfg.BaseDir
		targets = append(targets, watchTarget{
			process:  name,
			baseDir:  base,
			patterns: pcfg.Watch,
		})
		for _, pat := range pcfg.Watch {
			root := watchRootForPattern(base, pat)
			roots[root] = struct{}{}
		}
	}

	if len(targets) == 0 {
		return
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	defer fsw.Close()

	for root := range roots {
		_ = addRecursive(fsw, root)
	}

	var timerMu sync.Mutex
	timers := make(map[string]*time.Timer)

	triggerRestart := func(procName, relPath string) {
		timerMu.Lock()
		defer timerMu.Unlock()
		if existing, ok := timers[procName]; ok {
			existing.Stop()
		}
		timers[procName] = time.AfterFunc(w.debounce, func() {
			if ctx.Err() != nil {
				return
			}
			if mp, ok := w.mgr.procs[procName]; ok {
				w.mgr.emitSystemLog(mp, "file changed ("+relPath+"); restarting...")
			}
			_ = w.mgr.RestartProcess(procName)
		})
	}

	for {
		select {
		case <-ctx.Done():
			timerMu.Lock()
			for _, t := range timers {
				t.Stop()
			}
			timerMu.Unlock()
			return

		case ev, ok := <-fsw.Events:
			if !ok {
				return
			}
			if ev.Has(fsnotify.Create) {
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() && !defaultIgnoredDirs[info.Name()] {
					_ = addRecursive(fsw, ev.Name)
				}
			}
			if !(ev.Has(fsnotify.Write) || ev.Has(fsnotify.Create) || ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename)) {
				continue
			}

			for _, t := range targets {
				rel, err := filepath.Rel(t.baseDir, ev.Name)
				if err != nil {
					continue
				}
				relSlash := filepath.ToSlash(rel)
				if matchesAnyPattern(relSlash, t.patterns) {
					triggerRestart(t.process, relSlash)
				}
			}

		case _, ok := <-fsw.Errors:
			if !ok {
				return
			}
		}
	}
}

func watchRootForPattern(baseDir, pattern string) string {
	pat := filepath.ToSlash(pattern)
	// Take the literal prefix before any wildcard character.
	idx := strings.IndexAny(pat, "*?[")
	if idx == 0 {
		return baseDir
	}
	prefix := pat
	if idx > 0 {
		prefix = pat[:idx]
	}
	prefix = strings.TrimSuffix(prefix, "/")
	full := prefix
	if !filepath.IsAbs(full) {
		full = filepath.Join(baseDir, filepath.FromSlash(prefix))
	}
	info, err := os.Stat(full)
	if err != nil {
		dir := filepath.Dir(full)
		if _, derr := os.Stat(dir); derr == nil {
			return dir
		}
		return baseDir
	}
	if !info.IsDir() {
		return filepath.Dir(full)
	}
	return full
}

func addRecursive(fsw *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if defaultIgnoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			_ = fsw.Add(path)
		}
		return nil
	})
}

func matchesAnyPattern(relPath string, patterns []string) bool {
	for _, pat := range patterns {
		if matchGlob(filepath.ToSlash(pat), relPath) {
			return true
		}
	}
	return false
}

// matchGlob supports standard filepath.Match globs as well as `**` recursive globs.
func matchGlob(pattern, name string) bool {
	pattern = strings.TrimPrefix(pattern, "./")
	name = strings.TrimPrefix(name, "./")

	if strings.Contains(pattern, "**") {
		parts := strings.Split(pattern, "**")
		if len(parts) == 2 {
			prefix := strings.TrimSuffix(parts[0], "/")
			suffix := strings.TrimPrefix(parts[1], "/")
			if prefix != "" && !strings.HasPrefix(name, prefix+"/") && name != prefix {
				return false
			}
			if suffix == "" {
				return true
			}
			if ok, _ := filepath.Match(suffix, filepath.Base(name)); ok {
				return true
			}
			return strings.HasSuffix(name, suffix)
		}
	}

	if ok, _ := filepath.Match(pattern, name); ok {
		return true
	}
	// If pattern is a directory prefix (e.g. "src"), match anything inside it.
	trimmed := strings.TrimSuffix(pattern, "/")
	if name == trimmed || strings.HasPrefix(name, trimmed+"/") {
		return true
	}
	return false
}
