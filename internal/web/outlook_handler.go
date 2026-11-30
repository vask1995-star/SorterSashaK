package web

import (
	"net/http"
	"os"
	"strings"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/engine"
	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/outlook"
)

type outlookFetchRequest struct {
	OutlookFolder string `json:"outlook_folder"`
	DaysBack      int    `json:"days_back"`
	OnlyUnread    bool   `json:"only_unread"`
	IncomingDir   string `json:"incoming_dir"`
}

func (s *Server) handleOutlookFetch(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	var req outlookFetchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	folder := strings.TrimSpace(req.OutlookFolder)
	daysBack := req.DaysBack
	if daysBack <= 0 {
		daysBack = 3
	}
	incomingDir := strings.TrimSpace(req.IncomingDir)

	s.mu.Lock()
	if incomingDir == "" {
		incomingDir = s.settings.LastIncomingDir
	}
	s.mu.Unlock()

	if incomingDir == "" {
		writeError(w, http.StatusBadRequest, errIncomingDir)
		return
	}
	if _, err := engine.ValidatePathWithinRoot(incomingDir, incomingDir, true); err != nil {
		writeError(w, http.StatusBadRequest, errIncomingDir)
		return
	}
	if info, err := os.Stat(incomingDir); err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, errIncomingDir)
		return
	}

	s.mu.Lock()
	candidate := cloneSettings(s.settings)
	candidate.OutlookFolder = folder
	candidate.OutlookDaysBack = daysBack
	candidate.LastIncomingDir = incomingDir
	if err := config.ValidateAppSettings(candidate); err != nil {
		s.mu.Unlock()
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := config.SaveAppSettings(s.settingsPath, candidate); err != nil {
		s.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.settings = candidate
	rulesSnap := cloneRules(s.dispatcher.Rules)
	s.mu.Unlock()

	results, err := outlook.FetchMatchingEmails(folder, daysBack, req.OnlyUnread, incomingDir, rulesSnap)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if results == nil {
		results = []models.DispatchResult{}
	}
	writeJSON(w, http.StatusOK, results)
}
