package web

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/engine"
)

const auditHistoryFileName = "audit_history.json"

// AuditDeltaItem is one checklist position that changed between two audits.
type AuditDeltaItem struct {
	Well  string `json:"well"`
	Run   string `json:"run,omitempty"`
	Key   string `json:"key"`
	Label string `json:"label"`
}

// AuditDelta lists resolved and newly missing positions of the latest audit.
type AuditDelta struct {
	PrevCheckedAt string           `json:"prev_checked_at,omitempty"`
	Resolved      []AuditDeltaItem `json:"resolved,omitempty"`
	Added         []AuditDeltaItem `json:"added,omitempty"`
}

type auditMissingEntry struct {
	Run   string `json:"run,omitempty"`
	Key   string `json:"key"`
	Label string `json:"label"`
}

type wellAuditSnapshot struct {
	CheckedAt string              `json:"checked_at"`
	Missing   []auditMissingEntry `json:"missing"`
}

type auditHistoryFile struct {
	Wells map[string]wellAuditSnapshot `json:"wells"`
}

// auditHistoryPath keeps the history next to the persisted РКНБК state.
func (s *Server) auditHistoryPath() string {
	return filepath.Join(filepath.Dir(s.rknbkPath), auditHistoryFileName)
}

func (s *Server) loadAuditHistoryLocked() auditHistoryFile {
	history := auditHistoryFile{Wells: map[string]wellAuditSnapshot{}}
	data, err := os.ReadFile(s.auditHistoryPath())
	if errors.Is(err, os.ErrNotExist) {
		return history
	}
	if err != nil {
		log.Printf("WARN audit history read: %v", err)
		return history
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return history
	}
	var parsed auditHistoryFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		log.Printf("WARN audit history parse: %v", err)
		return history
	}
	if parsed.Wells != nil {
		history.Wells = parsed.Wells
	}
	return history
}

func (s *Server) saveAuditHistoryLocked(history auditHistoryFile) error {
	path := s.auditHistoryPath()
	file, err := os.CreateTemp(filepath.Dir(path), ".audit_history-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(history); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// recordAndCompareAuditHistory stores the current checklist and reports what
// changed against the previous snapshot of the same wells.
func (s *Server) recordAndCompareAuditHistory(wells []engine.WellAudit, checkedAt string) *AuditDelta {
	s.mu.Lock()
	defer s.mu.Unlock()

	history := s.loadAuditHistoryLocked()
	delta := &AuditDelta{}
	hasPrev := false
	for _, well := range wells {
		key := strings.ToUpper(strings.TrimSpace(well.Well))
		if key == "" {
			continue
		}
		curMissing, statuses := collectAuditState(well)
		if prev, ok := history.Wells[key]; ok && strings.TrimSpace(prev.CheckedAt) != "" {
			hasPrev = true
			if prev.CheckedAt > delta.PrevCheckedAt {
				delta.PrevCheckedAt = prev.CheckedAt
			}
			for _, entry := range prev.Missing {
				if isAuditResolved(statuses[auditStateKey(entry.Run, entry.Key)]) {
					delta.Resolved = append(delta.Resolved,
						AuditDeltaItem{Well: well.Well, Run: entry.Run, Key: entry.Key, Label: entry.Label})
				}
			}
			for _, entry := range curMissing {
				if !containsAuditMissing(prev.Missing, entry) {
					delta.Added = append(delta.Added,
						AuditDeltaItem{Well: well.Well, Run: entry.Run, Key: entry.Key, Label: entry.Label})
				}
			}
		}
		history.Wells[key] = wellAuditSnapshot{CheckedAt: checkedAt, Missing: curMissing}
	}
	if err := s.saveAuditHistoryLocked(history); err != nil {
		log.Printf("WARN audit history save: %v", err)
	}
	if !hasPrev {
		return nil
	}
	return delta
}

// collectAuditState returns the required MISSING rows and every status by key.
func collectAuditState(well engine.WellAudit) ([]auditMissingEntry, map[string]string) {
	missing := make([]auditMissingEntry, 0, 8)
	statuses := map[string]string{}
	collect := func(run string, item engine.AuditItem) {
		if strings.TrimSpace(item.Key) == "" {
			return
		}
		statuses[auditStateKey(run, item.Key)] = item.Status
		if item.Required && item.Status == "MISSING" {
			missing = append(missing, auditMissingEntry{Run: run, Key: item.Key, Label: item.Label})
		}
	}
	for _, card := range well.Cards {
		for _, item := range card.Items {
			collect(card.Run, item)
		}
	}
	for _, item := range well.WellItems {
		collect("", item)
	}
	return missing, statuses
}

func auditStateKey(run, key string) string {
	return strings.TrimSpace(run) + "|" + strings.TrimSpace(key)
}

func isAuditResolved(status string) bool {
	return status == "OK" || status == "IN_QUEUE"
}

func containsAuditMissing(entries []auditMissingEntry, target auditMissingEntry) bool {
	for _, entry := range entries {
		if strings.TrimSpace(entry.Run) == strings.TrimSpace(target.Run) && entry.Key == target.Key {
			return true
		}
	}
	return false
}
