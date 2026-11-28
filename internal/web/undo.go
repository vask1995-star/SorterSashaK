package web

import (
	"net/http"

	"drilling-dispatcher/internal/engine"
)

// handleUndo rolls back the last live dispatch run from last_run.json.
func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	lines, err := engine.UndoLastRun(s.lastRunPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "log": lines, "count": len(lines)})
}
