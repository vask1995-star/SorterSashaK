package web

import (
	"net/http"
	"os"
	"strings"

	"drilling-dispatcher/internal/config"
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
	if info, err := os.Stat(incomingDir); err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, errIncomingDir)
		return
	}

	s.mu.Lock()
	s.settings.OutlookFolder = folder
	s.settings.OutlookDaysBack = daysBack
	s.settings.LastIncomingDir = incomingDir
	saveErr := config.SaveAppSettings(s.settingsPath, s.settings)
	rules := s.dispatcher.Rules
	s.mu.Unlock()
	if saveErr != nil {
		writeError(w, http.StatusInternalServerError, saveErr)
		return
	}

	results, err := outlook.FetchMatchingEmails(folder, daysBack, req.OnlyUnread, incomingDir, rules)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if results == nil {
		results = []models.DispatchResult{}
	}
	writeJSON(w, http.StatusOK, results)
}
