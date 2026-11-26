package web

import (
	"context"
	"embed"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/engine"
	"drilling-dispatcher/internal/models"
)

//go:embed static/index.html
var staticFS embed.FS

// Server exposes the embedded UI and the JSON API.
type Server struct {
	mu           sync.Mutex
	dispatcher   *engine.Dispatcher
	rulesPath    string
	settingsPath string
	settings     *models.AppSettings
	rulesCount   int
	wellsCount   int
	padsCount    int
	shutdown     chan struct{}
	shutdownOnce sync.Once
}

// New builds a server bound to the executable directory (or CWD during go run).
func New() (*Server, error) { return newAt(resolveDataDir()) }

func newAt(dir string) (*Server, error) {
	srv := &Server{
		rulesPath:    filepath.Join(dir, "rules.json"),
		settingsPath: filepath.Join(dir, "settings.json"),
		shutdown:     make(chan struct{}),
	}

	rules, err := config.LoadRules(srv.rulesPath)
	if err != nil {
		return nil, err
	}
	settings, err := config.LoadAppSettings(srv.settingsPath)
	if err != nil {
		return nil, err
	}

	srv.settings = settings
	srv.dispatcher = engine.NewDispatcher(rules)
	srv.rulesCount = len(rules.CategoryRules)
	return srv, nil
}

// Handler wires the UI and all API routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/pads", s.handlePads)
	mux.HandleFunc("/api/reload", s.handleReload)
	mux.HandleFunc("/api/scan", s.handleScan)
	mux.HandleFunc("/api/browse", s.handleBrowse)
	mux.HandleFunc("/api/run", s.handleRun)
	mux.HandleFunc("/api/audit", s.handleAudit)
	mux.HandleFunc("/api/outlook/fetch", s.handleOutlookFetch)
	mux.HandleFunc("/api/shutdown", s.handleShutdown)
	return mux
}

// ShutdownSignal fires when the page requests a graceful stop.
func (s *Server) ShutdownSignal() <-chan struct{} { return s.shutdown }

type stateResponse struct {
	Settings   *models.AppSettings `json:"settings"`
	ActivePads []string            `json:"active_pads"`
	WellsCount int                 `json:"wells_count"`
	PadsCount  int                 `json:"pads_count"`
	RulesCount int                 `json:"rules_count"`
}

type runRequest struct {
	BaseWellsRoot string `json:"base_wells_root"`
	IncomingDir   string `json:"incoming_dir"`
	DryRun        bool   `json:"dry_run"`
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.state())
}

func (s *Server) state() stateResponse {
	return stateResponse{
		Settings:   s.settings,
		ActivePads: append([]string{}, s.dispatcher.Rules.ActivePads...),
		WellsCount: s.wellsCount,
		PadsCount:  s.padsCount,
		RulesCount: s.rulesCount,
	}
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	path, err := pickFolder(ctx)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	var req runRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.IncomingDir == "" {
		writeError(w, http.StatusBadRequest, errIncomingDir)
		return
	}
	info, err := os.Stat(req.IncomingDir)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, errIncomingDir)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings.BaseWellsRoot = req.BaseWellsRoot
	s.settings.LastIncomingDir = req.IncomingDir
	if err := config.SaveAppSettings(s.settingsPath, s.settings); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	wells, pads, err := s.discover()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.wellsCount, s.padsCount = wells, pads

	results := s.dispatcher.ProcessBatch(req.IncomingDir, req.DryRun, nil)
	if results == nil {
		results = []models.DispatchResult{}
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	s.shutdownOnce.Do(func() { close(s.shutdown) })
}

func (s *Server) discover() (int, int, error) {
	return s.dispatcher.DiscoverWells(s.settings.BaseWellsRoot)
}
