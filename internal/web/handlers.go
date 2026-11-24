package web

import (
	"net/http"

	"drilling-dispatcher/internal/config"
)

type scanRequest struct {
	BaseWellsRoot string `json:"base_wells_root"`
}

type padsRequest struct {
	ActivePads []string `json:"active_pads"`
}

func (s *Server) handlePads(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	var req padsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := config.SaveActivePads(s.rulesPath, req.ActivePads); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	rules, err := config.LoadRules(s.rulesPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.dispatcher.Rules = rules
	s.rulesCount = len(rules.CategoryRules)
	writeJSON(w, http.StatusOK, map[string]any{"active_pads": rules.ActivePads})
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := config.LoadRules(s.rulesPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.dispatcher.Rules = rules
	s.rulesCount = len(rules.CategoryRules)
	writeJSON(w, http.StatusOK, map[string]any{
		"active_pads": rules.ActivePads,
		"rules_count": s.rulesCount,
	})
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	var req scanRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings.BaseWellsRoot = req.BaseWellsRoot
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
	writeJSON(w, http.StatusOK, s.state())
}
