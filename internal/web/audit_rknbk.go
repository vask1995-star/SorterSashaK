package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const auditRKNBKFile = "audit_rknbk.json"

var (
	errRKNBKWell = errors.New("укажите скважину")
	errRKNBKRun  = errors.New("укажите рейс")
)

type auditRKNBKRequest struct {
	Well  string `json:"well"`
	Run   string `json:"run"`
	RKNBK bool   `json:"rknbk"`
}

func normalizeRKNBKWell(well string) string {
	return strings.ToUpper(strings.TrimSpace(well))
}

func (s *Server) loadAuditRKNBKLocked() (map[string]map[string]bool, error) {
	data, err := os.ReadFile(s.rknbkPath)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	state := map[string]map[string]bool{}
	if len(strings.TrimSpace(string(data))) == 0 {
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, err
	}
	if state == nil {
		state = map[string]map[string]bool{}
	}
	return state, nil
}

func (s *Server) saveAuditRKNBKLocked(state map[string]map[string]bool) error {
	file, err := os.CreateTemp(filepath.Dir(s.rknbkPath), ".audit_rknbk-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(state); err != nil {
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.rknbkPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Server) handleAuditRKNBK(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	var req auditRKNBKRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	well := normalizeRKNBKWell(req.Well)
	run := strings.TrimSpace(req.Run)
	if well == "" {
		writeError(w, http.StatusBadRequest, errRKNBKWell)
		return
	}
	if run == "" {
		writeError(w, http.StatusBadRequest, errRKNBKRun)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadAuditRKNBKLocked()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if req.RKNBK {
		if state[well] == nil {
			state[well] = map[string]bool{}
		}
		state[well][run] = true
	} else if runs, ok := state[well]; ok {
		delete(runs, run)
		if len(runs) == 0 {
			delete(state, well)
		}
	}
	if err := s.saveAuditRKNBKLocked(state); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "well": well, "run": run, "rknbk": req.RKNBK,
	})
}

// resolveAuditRKNBKRuns merges persisted per-run flags with the query override.
func resolveAuditRKNBKRuns(persisted map[string]map[string]bool, well string, queryRuns []string) map[string]bool {
	result := map[string]bool{}
	key := normalizeRKNBKWell(well)
	for savedWell, runs := range persisted {
		if normalizeRKNBKWell(savedWell) != key {
			continue
		}
		for run, enabled := range runs {
			run = strings.TrimSpace(run)
			if enabled && run != "" {
				result[run] = true
			}
		}
	}
	for _, run := range queryRuns {
		run = strings.TrimSpace(run)
		if run != "" {
			result[run] = true
		}
	}
	return result
}
