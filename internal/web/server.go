package web

import (
	"context"
	"embed"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	discoverMu   sync.Mutex
	feedbackMu   sync.Mutex
	dispatcher   *engine.Dispatcher
	rulesPath    string
	settingsPath string
	lastRunPath  string
	feedbackPath string
	rknbkPath    string
	csrfToken    string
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
		lastRunPath:  filepath.Join(dir, "last_run.json"),
		feedbackPath: filepath.Join(dir, feedbackFile),
		rknbkPath:    filepath.Join(dir, auditRKNBKFile),
		csrfToken:    newCSRFToken(),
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

// Handler wires the UI and all API routes with loopback, Origin and CSRF protection.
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
	mux.HandleFunc("/api/audit/rknbk", s.handleAuditRKNBK)
	mux.HandleFunc("/api/outlook/fetch", s.handleOutlookFetch)
	mux.HandleFunc("/api/undo", s.handleUndo)
	mux.HandleFunc("/api/rules", s.handleRulesCollection)
	mux.HandleFunc("/api/rules/reorder", s.handleRulesReorder)
	mux.HandleFunc("/api/rules/{index}", s.handleRuleItem)
	mux.HandleFunc("/api/quarantine/resolve", s.handleQuarantineResolve)
	mux.HandleFunc("/api/dev-feedback", s.handleDevFeedbackCollection)
	mux.HandleFunc("/api/dev-feedback/{id}", s.handleDevFeedbackItem)
	mux.HandleFunc("/api/shutdown", s.handleShutdown)
	return s.securityMiddleware(mux)
}

// ShutdownSignal fires when the page requests a graceful stop.
func (s *Server) ShutdownSignal() <-chan struct{} { return s.shutdown }

type stateResponse struct {
	Settings     *models.AppSettings   `json:"settings"`
	ActivePads   []string              `json:"active_pads"`
	Wells        []string              `json:"wells"`
	Rules        []models.CategoryRule `json:"rules"`
	WellsCount   int                   `json:"wells_count"`
	PadsCount    int                   `json:"pads_count"`
	RulesCount   int                   `json:"rules_count"`
	BuildVersion string                `json:"build_version"`
	BuildTime    string                `json:"build_time"`
	CanUndo      bool                  `json:"can_undo"`
	LastRunCount int                   `json:"last_run_count"`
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
	html := strings.Replace(string(data), "</head>", `<meta name="csrf-token" content="`+s.csrfToken+`">`+"\n</head>", 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(html))
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.state())
}

func (s *Server) state() stateResponse {
	canUndo := false
	lastRunCount := 0
	if manifest, err := engine.LoadLastRun(s.lastRunPath); err == nil && manifest != nil {
		lastRunCount = len(manifest.Records)
		canUndo = lastRunCount > 0
	}
	return stateResponse{
		Settings:     cloneSettings(s.settings),
		ActivePads:   append([]string{}, s.dispatcher.Rules.ActivePads...),
		Wells:        s.dispatcher.WellIDs(),
		Rules:        append([]models.CategoryRule{}, s.dispatcher.Rules.CategoryRules...),
		WellsCount:   s.wellsCount,
		PadsCount:    s.padsCount,
		RulesCount:   s.rulesCount,
		BuildVersion: BuildVersion,
		BuildTime:    BuildTime,
		CanUndo:      canUndo,
		LastRunCount: lastRunCount,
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
	if _, err := engine.ValidatePathWithinRoot(req.IncomingDir, req.IncomingDir, true); err != nil {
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
	candidate := cloneSettings(s.settings)
	candidate.BaseWellsRoot = req.BaseWellsRoot
	candidate.LastIncomingDir = req.IncomingDir
	if err := config.ValidateAppSettings(candidate); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	wells, pads, err := s.dispatcher.DiscoverWells(candidate.BaseWellsRoot)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := config.SaveAppSettings(s.settingsPath, candidate); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.settings = candidate
	s.wellsCount, s.padsCount = wells, pads

	s.dispatcher.Undo = nil
	if !req.DryRun {
		s.dispatcher.Undo = engine.NewUndoRecorder()
	}
	results := s.dispatcher.ProcessBatch(req.IncomingDir, req.DryRun, nil)
	if results == nil {
		results = []models.DispatchResult{}
	}
	if !req.DryRun {
		recorder := s.dispatcher.Undo
		s.dispatcher.Undo = nil
		if recorder != nil && len(recorder.Records) > 0 {
			if err := engine.SaveLastRun(s.lastRunPath, recorder.Manifest()); err != nil {
				writeError(w, http.StatusInternalServerError, err)
				return
			}
		}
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
