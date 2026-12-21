package web

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wildandhya/devrun/internal/engine"
)

//go:embed static/*
var staticFS embed.FS

// Server serves the embedded Web Dashboard and its JSON/SSE endpoints.
type Server struct {
	mgr     *engine.Manager
	version string
	addr    string
	ln      net.Listener
	http    *http.Server
}

type dagNode struct {
	Name   string               `json:"name"`
	Group  string               `json:"group"`
	Status engine.ProcessStatus `json:"status"`
	Ports  []int                `json:"ports,omitempty"`
}

type dagEdge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Condition string `json:"condition"`
}

type dagResponse struct {
	Order []string  `json:"order"`
	Nodes []dagNode `json:"nodes"`
	Edges []dagEdge `json:"edges"`
}

// NewServer creates a Web Dashboard HTTP server bound to addr (e.g. "127.0.0.1:7777").
func NewServer(mgr *engine.Manager, addr, version string) *Server {
	s := &Server{
		mgr:     mgr,
		version: version,
		addr:    addr,
	}
	s.http = &http.Server{Handler: s.Handler()}
	return s
}

// Handler returns the HTTP handler (useful for tests).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/processes", s.handleProcesses)
	mux.HandleFunc("GET /api/dag", s.handleDAG)
	mux.HandleFunc("GET /api/timeline", s.handleTimeline)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("POST /api/processes/{name}/start", s.handleStart)
	mux.HandleFunc("POST /api/processes/{name}/stop", s.handleStop)
	mux.HandleFunc("POST /api/processes/{name}/restart", s.handleRestart)
	mux.HandleFunc("POST /api/processes/{name}/clear", s.handleClear)
	mux.HandleFunc("POST /api/clear-all", s.handleClearAll)
	mux.HandleFunc("POST /api/restart-all", s.handleRestartAll)

	sub, err := fs.Sub(staticFS, "static")
	if err == nil {
		mux.Handle("GET /", http.FileServer(http.FS(sub)))
	}
	return mux
}

// Start binds the TCP listener and starts serving in the background.
func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("starting web dashboard on %s: %w", s.addr, err)
	}
	s.ln = ln
	go func() {
		_ = s.http.Serve(ln)
	}()
	return nil
}

// Addr returns the bound listener address.
func (s *Server) Addr() string {
	if s.ln != nil {
		return s.ln.Addr().String()
	}
	return s.addr
}

// Close gracefully shuts down the web server.
func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	if s.ln != nil {
		_ = s.ln.Close()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"project":    s.mgr.Config().Project.Name,
		"started_at": s.mgr.StartedAt(),
		"version":    s.version,
	})
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Snapshots())
}

func (s *Server) handleDAG(w http.ResponseWriter, r *http.Request) {
	dag := s.mgr.DAG()
	snaps := s.mgr.Snapshots()
	byName := make(map[string]engine.ProcessSnapshot, len(snaps))
	for _, sn := range snaps {
		byName[sn.Name] = sn
	}

	nodes := make([]dagNode, 0, len(dag.Order))
	var edges []dagEdge
	for _, name := range dag.Order {
		sn := byName[name]
		nodes = append(nodes, dagNode{
			Name:   name,
			Group:  sn.Group,
			Status: sn.Status,
			Ports:  sn.Ports,
		})
		for dep, cond := range dag.Deps[name] {
			edges = append(edges, dagEdge{
				From:      dep,
				To:        name,
				Condition: string(cond),
			})
		}
	}
	writeJSON(w, http.StatusOK, dagResponse{
		Order: dag.Order,
		Nodes: nodes,
		Edges: edges,
	})
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Timeline())
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	proc := q.Get("process")
	level := engine.ParseLogLevel(q.Get("level"))
	grep := q.Get("grep")
	tail := 500
	if t := q.Get("tail"); t != "" {
		if parsed, err := strconv.Atoi(t); err == nil && parsed > 0 {
			tail = parsed
		}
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
	grepLower := strings.ToLower(grep)

	filtered := make([]engine.LogEntry, 0, len(entries))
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
	if len(filtered) > tail {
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
	writeJSON(w, http.StatusOK, map[string]string{"status": "starting"})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mgr.StopProcess(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.mgr.RestartProcess(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarted"})
}

func (s *Server) handleClear(w http.ResponseWriter, r *http.Request) {
	s.mgr.ClearLogs(r.PathValue("name"))
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (s *Server) handleClearAll(w http.ResponseWriter, r *http.Request) {
	s.mgr.ClearLogs("")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (s *Server) handleRestartAll(w http.ResponseWriter, r *http.Request) {
	go s.mgr.RestartAll()
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarting_all"})
}
