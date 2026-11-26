package web

import (
	"net/http"
	"strings"
	"time"

	"drilling-dispatcher/internal/engine"
)

type auditResponse struct {
	Wells       []engine.WellAudit `json:"wells"`
	GeneratedAt string             `json:"generated_at"`
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, errAuditMethod)
		return
	}
	pad := strings.TrimSpace(r.URL.Query().Get("pad"))
	well := strings.TrimSpace(r.URL.Query().Get("well"))

	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(s.settings.BaseWellsRoot) == "" {
		writeError(w, http.StatusBadRequest, errAuditRoot)
		return
	}
	if len(s.dispatcher.WellsMap) == 0 {
		if _, _, err := s.discover(); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}

	queue := engine.CollectIncomingFiles(s.settings.LastIncomingDir)
	targets := s.dispatcher.AuditTargets(pad, well)
	wells := make([]engine.WellAudit, 0, len(targets))
	for _, target := range targets {
		wells = append(wells, engine.AuditWellRuns(target.Dir, target.Well, queue))
	}
	writeJSON(w, http.StatusOK, auditResponse{
		Wells:       wells,
		GeneratedAt: time.Now().Format(time.RFC3339),
	})
}
