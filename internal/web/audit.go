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
	Log         []auditLogEntry      `json:"log"`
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
	started := time.Now()

	s.mu.Lock()
	root := strings.TrimSpace(s.settings.BaseWellsRoot)
	queueDir := s.settings.LastIncomingDir
	needDiscover := len(s.dispatcher.WellsMap) == 0
	s.mu.Unlock()

	if root == "" {
		log.Printf("ERROR audit: %v", errAuditRoot)
		writeError(w, http.StatusBadRequest, errAuditRoot)
		return
	}
	if needDiscover {
		s.mu.Lock()
		_, _, err := s.discover()
		s.mu.Unlock()
		if err != nil {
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

	log.Printf("INFO audit start pad=%q well=%q scan=%d options=%d", pad, well, len(targets), len(options))

	ctx, cancel := context.WithTimeout(r.Context(), auditTimeout)
	defer cancel()

	type scanResult struct{ wells []engine.WellAudit }
	resultCh := make(chan scanResult, 1)
	go func() {
		queue := engine.CollectIncomingFiles(queueDir)
		wells := make([]engine.WellAudit, 0, len(targets))
		for _, target := range targets {
			select {
			case <-ctx.Done():
				return
			default:
			}
			wells = append(wells, engine.AuditWellRuns(target.Dir, target.Well, queue))
		}
		resultCh <- scanResult{wells: wells}
	}()

	var wells []engine.WellAudit
	select {
	case result := <-resultCh:
		wells = result.wells
	case <-ctx.Done():
		log.Printf("ERROR audit timeout pad=%q well=%q: %v", pad, well, ctx.Err())
		writeError(w, http.StatusGatewayTimeout, errAuditTimeout)
		return
	}

	elapsed := time.Since(started)
	log.Printf("INFO audit done wells=%d elapsed=%s", len(wells), elapsed)
	writeJSON(w, http.StatusOK, auditResponse{
		Wells:       wells,
		Options:     options,
		GeneratedAt: time.Now().Format(time.RFC3339),
		ElapsedMS:   elapsed.Milliseconds(),
		Log: []auditLogEntry{
			{Level: "INFO", Text: "Аудит Nextcloud: скважин " + strconv.Itoa(len(targets))},
			{Level: "OK", Text: "Аудит завершён за " + elapsed.Round(time.Millisecond).String()},
		},
	})
}
