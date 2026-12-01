package web

import (
	"errors"
	"net/http"
	"strings"
)

// FeedbackNote is a single UI review remark produced by the dev-feedback widget.
type FeedbackNote struct {
	ID          string `json:"id"`
	CreatedAt   string `json:"created_at"`
	Tab         string `json:"tab"`
	Subtab      string `json:"subtab"`
	Kind        string `json:"kind"`
	Selector    string `json:"selector"`
	ElementText string `json:"element_text"`
	Comment     string `json:"comment"`
	Status      string `json:"status"`
}

// FeedbackPatch carries optional updates for a single note.
type FeedbackPatch struct {
	Status  *string `json:"status"`
	Comment *string `json:"comment"`
	Kind    *string `json:"kind"`
}

func (s *Server) handleDevFeedbackCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.feedbackMu.Lock()
		notes, err := s.loadFeedbackLocked()
		s.feedbackMu.Unlock()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, notes)
	case http.MethodPost:
		s.createFeedback(w, r)
	default:
		w.Header().Set("Allow", http.MethodGet+", "+http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, errors.New("требуется GET или POST"))
	}
}

func (s *Server) createFeedback(w http.ResponseWriter, r *http.Request) {
	var note FeedbackNote
	if err := decodeJSON(r, &note); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	note, err := normalizeNewFeedback(note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.feedbackMu.Lock()
	defer s.feedbackMu.Unlock()
	notes, err := s.loadFeedbackLocked()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, existing := range notes {
		if existing.ID == note.ID {
			writeError(w, http.StatusConflict, errors.New("заметка с таким id уже существует"))
			return
		}
	}
	notes = append(notes, note)
	if err := s.saveFeedbackLocked(notes); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, note)
}

func (s *Server) handleDevFeedbackItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodPatch+", "+http.MethodDelete)
		writeError(w, http.StatusMethodNotAllowed, errors.New("требуется PATCH или DELETE"))
		return
	}

	var patch FeedbackPatch
	if r.Method == http.MethodPatch {
		if err := decodeJSON(r, &patch); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	id := strings.TrimSpace(r.PathValue("id"))

	s.feedbackMu.Lock()
	defer s.feedbackMu.Unlock()
	notes, err := s.loadFeedbackLocked()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	idx := -1
	for i := range notes {
		if notes[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeError(w, http.StatusNotFound, errors.New("заметка не найдена"))
		return
	}

	if r.Method == http.MethodDelete {
		remaining := append(notes[:idx:idx], notes[idx+1:]...)
		if err := s.saveFeedbackLocked(remaining); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	note := notes[idx]
	if patch.Status != nil {
		status, err := parseFeedbackStatus(*patch.Status)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		note.Status = status
	}
	if patch.Kind != nil {
		kind, err := parseFeedbackKind(*patch.Kind)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		note.Kind = kind
	}
	if patch.Comment != nil {
		comment := strings.TrimSpace(*patch.Comment)
		if comment == "" {
			writeError(w, http.StatusBadRequest, errors.New("комментарий обязателен"))
			return
		}
		note.Comment = truncateRunes(comment, 10000)
	}

	notes[idx] = note
	if err := s.saveFeedbackLocked(notes); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, note)
}
