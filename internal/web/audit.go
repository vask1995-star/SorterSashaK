package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"drilling-dispatcher/internal/engine"
	"drilling-dispatcher/internal/models"
)

const auditTimeout = 10 * time.Second

var errAuditTimeout = errors.New("аудит Nextcloud не ответил за 10 секунд")

type auditLogEntry struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

type auditResponse struct {
	Wells       []engine.WellAudit   `json:"wells"`
	Options     []engine.AuditTarget `json:"options"`
	GeneratedAt string               `json:"generated_at"`
	ElapsedMS   int64                `json:"elapsed_ms"`
	RKNBK       bool                 `json:"rknbk"`
	Log         []auditLogEntry      `json:"log"`
	Delta       *AuditDelta          `json:"delta,omitempty"`
}

// parseBoolQuery treats 1, true, yes and on as enabled, case-insensitively.
func parseBoolQuery(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		log.Printf("ERROR audit: %v", errAuditMethod)
		writeError(w, http.StatusMethodNotAllowed, errAuditMethod)
		return
	}
	pad := strings.TrimSpace(r.URL.Query().Get("pad"))
	well := strings.TrimSpace(r.URL.Query().Get("well"))
	rknbk := parseBoolQuery(r.URL.Query().Get("rknbk"))
	queryRuns := []string{}
	if raw := strings.TrimSpace(r.URL.Query().Get("rknbk_runs")); raw != "" {
		queryRuns = strings.Split(raw, ",")
	}
	started := time.Now()

	s.mu.Lock()
	root := strings.TrimSpace(s.settings.BaseWellsRoot)
	queueDir := s.settings.LastIncomingDir
	needDiscover := len(s.dispatcher.WellsMap) == 0
	rulesSnap := cloneRules(s.dispatcher.Rules)
	persistedRKNBK, rknbkErr := s.loadAuditRKNBKLocked()
	s.mu.Unlock()
	if rknbkErr != nil {
		log.Printf("WARN audit rknbk state: %v", rknbkErr)
	}

	if root == "" {
		log.Printf("ERROR audit: %v", errAuditRoot)
		writeError(w, http.StatusBadRequest, errAuditRoot)
		return
	}
	if needDiscover {
		if err := s.discoverForAudit(root, rulesSnap); err != nil {
			log.Printf("ERROR audit discover: %v", err)
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}

	s.mu.Lock()
	options := s.dispatcher.AuditTargets(pad, "")
	targets := options
	if well != "" {
		targets = s.dispatcher.AuditTargets(pad, well)
	} else if len(targets) > 1 {
		targets = targets[:1]
	}
	s.mu.Unlock()

	log.Printf("INFO audit start pad=%q well=%q scan=%d options=%d%s", pad, well, len(targets), len(options), auditModeLabel(rknbk))

	ctx, cancel := context.WithTimeout(r.Context(), auditTimeout)
	defer cancel()

	type scanResult struct{ wells []engine.WellAudit }
	resultCh := make(chan scanResult, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		queue := engine.CollectIncomingFilesContext(ctx, queueDir)
		wells := make([]engine.WellAudit, 0, len(targets))
		for _, target := range targets {
			if ctx.Err() != nil {
				return
			}
			wells = append(wells, engine.AuditWellRunsWithOptions(ctx, target.Dir, target.Well, queue,
				engine.AuditOptions{
					RKNBK:     rknbk,
					RKNBKRuns: resolveAuditRKNBKRuns(persistedRKNBK, target.Well, queryRuns),
				}))
		}
		if ctx.Err() != nil {
			return
		}
		resultCh <- scanResult{wells: wells}
	}()

	var wells []engine.WellAudit
	select {
	case result := <-resultCh:
		wells = result.wells
		<-done
	case <-ctx.Done():
		cancel()
		<-done
		log.Printf("ERROR audit timeout pad=%q well=%q: %v", pad, well, ctx.Err())
		writeError(w, http.StatusGatewayTimeout, errAuditTimeout)
		return
	}

	elapsed := time.Since(started)
	log.Printf("INFO audit done wells=%d elapsed=%s", len(wells), elapsed)
	nowStr := time.Now().Format(time.RFC3339)
	delta := s.recordAndCompareAuditHistory(wells, nowStr)
	writeJSON(w, http.StatusOK, auditResponse{
		Wells:       wells,
		Options:     options,
		GeneratedAt: nowStr,
		Delta:       delta,
		ElapsedMS:   elapsed.Milliseconds(),
		RKNBK:       rknbk,
		Log: []auditLogEntry{
			{Level: "INFO", Text: "Аудит Nextcloud: скважин " + strconv.Itoa(len(targets))},
			{Level: "OK", Text: "Аудит завершён за " + elapsed.Round(time.Millisecond).String()},
		},
	})
}

// auditModeLabel appends the РКНБК marker to the start log line when enabled.
func auditModeLabel(rknbk bool) string {
	if rknbk {
		return " (РКНБК)"
	}
	return ""
}

func (s *Server) discoverForAudit(root string, rulesSnap *models.RulesConfig) error {
	s.discoverMu.Lock()
	defer s.discoverMu.Unlock()

	s.mu.Lock()
	alreadyDiscovered := len(s.dispatcher.WellsMap) > 0
	s.mu.Unlock()
	if alreadyDiscovered {
		return nil
	}

	tmp := engine.NewDispatcher(rulesSnap)
	wells, pads, err := tmp.DiscoverWells(root)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(s.settings.BaseWellsRoot) == root {
		s.dispatcher.BaseRoot = tmp.BaseRoot
		s.dispatcher.WellsMap = tmp.WellsMap
		s.dispatcher.PadsMap = tmp.PadsMap
		s.wellsCount, s.padsCount = wells, pads
	}
	return nil
}
