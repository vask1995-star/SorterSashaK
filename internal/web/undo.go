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

	var roots []string
	if s.settings != nil {
		if s.settings.BaseWellsRoot != "" {
			roots = append(roots, s.settings.BaseWellsRoot)
		}
		if s.settings.LastIncomingDir != "" {
			roots = append(roots, s.settings.LastIncomingDir)
		}
	}

	lines, err := engine.UndoLastRunWithRoots(s.lastRunPath, roots...)
	if err != nil {
		if len(lines) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"ok":    false,
				"error": err.Error(),
				"log":   lines,
				"count": len(lines),
			})
			return
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "log": lines, "count": len(lines)})
}
