package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	feedbackFile         = "dev_feedback.json"
	feedbackStatusOpen   = "open"
	feedbackStatusDone   = "done"
	feedbackKindFix      = "fix"
	feedbackKindAddition = "addition"
)

var feedbackSeq uint64

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func (s *Server) loadFeedbackLocked() ([]FeedbackNote, error) {
	data, err := os.ReadFile(s.feedbackPath)
	if errors.Is(err, os.ErrNotExist) {
		return []FeedbackNote{}, nil
	}
	if err != nil {
		return nil, err
	}
	notes := []FeedbackNote{}
	if len(strings.TrimSpace(string(data))) == 0 {
		return notes, nil
	}
	if err := json.Unmarshal(data, &notes); err != nil {
		return nil, err
	}
	if notes == nil {
		notes = []FeedbackNote{}
	}
	return notes, nil
}

func (s *Server) saveFeedbackLocked(notes []FeedbackNote) error {
	file, err := os.CreateTemp(filepath.Dir(s.feedbackPath), ".dev_feedback-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(notes); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.feedbackPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func normalizeFeedbackStatus(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), feedbackStatusDone) {
		return feedbackStatusDone
	}
	return feedbackStatusOpen
}

func parseFeedbackStatus(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case feedbackStatusOpen:
		return feedbackStatusOpen, nil
	case feedbackStatusDone:
		return feedbackStatusDone, nil
	default:
		return "", errors.New("статус должен быть open или done")
	}
}

func parseFeedbackKind(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case feedbackKindFix:
		return feedbackKindFix, nil
	case feedbackKindAddition:
		return feedbackKindAddition, nil
	default:
		return "", errors.New("тип должен быть fix или addition")
	}
}

func newFeedbackID() string {
	return fmt.Sprintf("fb-%d-%d", time.Now().UnixMilli(), atomic.AddUint64(&feedbackSeq, 1))
}

func normalizeNewFeedback(note FeedbackNote) (FeedbackNote, error) {
	note.Comment = strings.TrimSpace(note.Comment)
	if note.Comment == "" {
		return note, errors.New("комментарий обязателен")
	}
	note.Comment = truncateRunes(note.Comment, 10000)

	kind, err := parseFeedbackKind(note.Kind)
	if err != nil {
		if strings.TrimSpace(note.Kind) != "" {
			return note, err
		}
		kind = feedbackKindFix
	}
	note.Kind = kind

	note.Status = normalizeFeedbackStatus(note.Status)
	note.Tab = truncateRunes(strings.TrimSpace(note.Tab), 200)
	note.Subtab = truncateRunes(strings.TrimSpace(note.Subtab), 200)
	note.Selector = truncateRunes(strings.TrimSpace(note.Selector), 1000)
	note.ElementText = truncateRunes(strings.TrimSpace(note.ElementText), 2000)

	note.ID = strings.TrimSpace(note.ID)
	if note.ID == "" {
		note.ID = newFeedbackID()
	}
	note.CreatedAt = strings.TrimSpace(note.CreatedAt)
	if note.CreatedAt == "" {
		note.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return note, nil
}
