package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wildandhya/devrun/internal/engine"
)

// Server exposes the orchestrator Control API over a local Unix domain socket.
type Server struct {
	mgr        *engine.Manager
	version    string
	socketPath string
	onShutdown func()

	ln   net.Listener
	http *http.Server
}

// NewServer creates a Control API server bound to mgr.
func NewServer(mgr *engine.Manager, socketPath, version string, onShutdown func()) *Server {
	s := &Server{
		mgr:        mgr,
		version:    version,
		socketPath: socketPath,
		onShutdown: onShutdown,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", s.handleInfo)
	mux.HandleFunc("GET /v1/processes", s.handleProcesses)
	mux.HandleFunc("GET /v1/timeline", s.handleTimeline)
	mux.HandleFunc("GET /v1/logs", s.handleLogs)
	mux.HandleFunc("GET /v1/events", s.handleEvents)
	mux.HandleFunc("POST /v1/processes/{name}/start", s.handleStart)
	mux.HandleFunc("POST /v1/processes/{name}/stop", s.handleStop)
	mux.HandleFunc("POST /v1/processes/{name}/restart", s.handleRestart)
	mux.HandleFunc("POST /v1/processes/{name}/clear", s.handleClear)
	mux.HandleFunc("POST /v1/clear-all", s.handleClearAll)
	mux.HandleFunc("POST /v1/restart-all", s.handleRestartAll)
	mux.HandleFunc("POST /v1/shutdown", s.handleShutdown)

	s.http = &http.Server{Handler: mux}
	return s
}

// SocketPath returns the active Unix domain socket path.
func (s *Server) SocketPath() string { return s.socketPath }

// Start binds the Unix socket and begins serving in the background.
func (s *Server) Start() error {
	// Clean up stale socket file if no active server answers.
	if _, err := os.Stat(s.socketPath); err == nil {
		conn, dialErr := net.DialTimeout("unix", s.socketPath, 150*time.Millisecond)
		if dialErr == nil {
			conn.Close()
			return fmt.Errorf("another devrun instance is already running for this config (%s)\nHint: run 'devrun ls' to see running instances, 'devrun attach' to connect, or 'devrun down' to stop it", s.socketPath)
		}
		_ = os.Remove(s.socketPath)
	}

	ln, err := net.Listen("unix", s.socketPath)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", s.socketPath, err)
	}
	_ = os.Chmod(s.socketPath, 0o600)
	s.ln = ln

	go func() {
		_ = s.http.Serve(ln)
	}()
	return nil
}

// Close stops the HTTP server and removes the Unix socket file.
func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	if s.ln != nil {
		_ = s.ln.Close()
	}
	_ = os.Remove(s.socketPath)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, InfoResponse{
		Project:    s.mgr.Config().Project.Name,
		ConfigPath: s.mgr.Config().ConfigPath,
		PID:        os.Getpid(),
		StartedAt:  s.mgr.StartedAt(),
		Version:    s.version,
	})
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Snapshots())
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Timeline())
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	proc := q.Get("process")
	level := engine.ParseLogLevel(q.Get("level"))
	grep := q.Get("grep")
	tail := 0
	if t := q.Get("tail"); t != "" {
		tail, _ = strconv.Atoi(t)
	}

	var entries []engine.LogEntry
	if proc != "" {
		entries = s.mgr.ProcessLogs(proc)
	} else {
		entries = s.mgr.AllLogs()
	}

	var re *regexp.Regexp
	if grep != "" {
		re, _ = regexp.Compile("(?i)" + grep)
	}

	filtered := make([]engine.LogEntry, 0, len(entries))
	grepLower := strings.ToLower(grep)
	for _, e := range entries {
		if level != engine.LevelUnknown && e.Level < level {
			continue
		}
		if grep != "" {
			if re != nil {
				if !re.MatchString(e.Raw) && !re.MatchString(e.Message) {
					continue
				}
			} else if !strings.Contains(strings.ToLower(e.Raw), grepLower) {
				continue
			}
		}
		filtered = append(filtered, e)
	}

	if tail > 0 && len(filtered) > tail {
		filtered = filtered[len(filtered)-tail:]
	}
	writeJSON(w, http.StatusOK, filtered)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher.Flush()

	evCh := s.mgr.Subscribe()
	defer s.mgr.Unsubscribe(evCh)

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-evCh:
			if !ok {
				return
			}
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
			if ev.Type == engine.EventShutdown {
				return
			}
		}
	}
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mgr.StartProcess(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "starting", "process": name})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mgr.StopProcess(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped", "process": name})
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mgr.RestartProcess(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarted", "process": name})
}

func (s *Server) handleClear(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.mgr.ClearLogs(name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared", "process": name})
}

func (s *Server) handleClearAll(w http.ResponseWriter, r *http.Request) {
	s.mgr.ClearLogs("")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (s *Server) handleRestartAll(w http.ResponseWriter, r *http.Request) {
	go s.mgr.RestartAll()
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarting_all"})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "shutting_down"})
	if s.onShutdown != nil {
		go s.onShutdown()
	} else {
		go s.mgr.StopAll()
	}
}
