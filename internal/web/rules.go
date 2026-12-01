package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/models"
)

// normalizeAndValidateRule trims, normalizes and checks a single category rule.
func normalizeAndValidateRule(rule models.CategoryRule) (models.CategoryRule, error) {
	rule.Name = strings.TrimSpace(rule.Name)
	rule.TargetSubfolder = strings.TrimSpace(rule.TargetSubfolder)
	rule.AppendRunSubfolder = strings.TrimSpace(rule.AppendRunSubfolder)
	if rule.Name == "" {
		return rule, errors.New("укажите название правила")
	}

	rule.Keywords = normalizeRuleKeywords(rule.Keywords)
	rule.Extensions = normalizeRuleExtensions(rule.Extensions)
	if len(rule.Keywords) == 0 && len(rule.Extensions) == 0 {
		return rule, errors.New("укажите хотя бы одно ключевое слово или расширение")
	}

	if !rule.Delete {
		if rule.TargetSubfolder == "" {
			return rule, errors.New("укажите папку назначения")
		}
		if strings.EqualFold(rule.TargetSubfolder, "_UNCLASSIFIED") {
			return rule, errors.New("папка назначения не может быть _UNCLASSIFIED")
		}
	}
	if err := config.ValidateRules(&models.RulesConfig{CategoryRules: []models.CategoryRule{rule}}); err != nil {
		return rule, err
	}
	return rule, nil
}

// saveAndReloadRules persists rules and refreshes the in-memory dispatcher.
// Callers must hold s.mu.
func (s *Server) saveAndReloadRules(cfg *models.RulesConfig) error {
	if err := config.SaveRules(s.rulesPath, cfg); err != nil {
		return err
	}
	reloaded, err := config.LoadRules(s.rulesPath)
	if err != nil {
		return err
	}
	s.dispatcher.Rules = reloaded
	s.rulesCount = len(reloaded.CategoryRules)
	return nil
}

// insertRule places rule at the top (index 0) or at the bottom.
func insertRule(rules []models.CategoryRule, rule models.CategoryRule, position string) ([]models.CategoryRule, int) {
	if strings.EqualFold(strings.TrimSpace(position), "top") {
		out := make([]models.CategoryRule, 0, len(rules)+1)
		out = append(out, rule)
		out = append(out, rules...)
		return out, 0
	}
	out := make([]models.CategoryRule, 0, len(rules)+1)
	out = append(out, rules...)
	out = append(out, rule)
	return out, len(out) - 1
}

func (s *Server) writeRules(w http.ResponseWriter, status int, extra map[string]any) {
	extra["ok"] = true
	extra["rules"] = s.dispatcher.Rules.CategoryRules
	extra["rules_count"] = s.rulesCount
	writeJSON(w, status, extra)
}

func (s *Server) handleRulesCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, errors.New("требуется POST"))
		return
	}
	var req struct {
		Rule     models.CategoryRule `json:"rule"`
		Position string              `json:"position"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rule, err := normalizeAndValidateRule(req.Rule)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cloned := cloneRules(s.dispatcher.Rules)
	var idx int
	cloned.CategoryRules, idx = insertRule(cloned.CategoryRules, rule, req.Position)
	if err := config.ValidateRules(cloned); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.saveAndReloadRules(cloned); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.writeRules(w, http.StatusCreated, map[string]any{"index": idx, "rule": rule})
}

func (s *Server) handleRulesReorder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, errors.New("требуется POST"))
		return
	}
	var req struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cloned := cloneRules(s.dispatcher.Rules)
	n := len(cloned.CategoryRules)
	if req.From < 0 || req.From >= n || req.To < 0 || req.To >= n {
		writeError(w, http.StatusBadRequest, errors.New("некорректный индекс правила"))
		return
	}
	rule := cloned.CategoryRules[req.From]
	without := make([]models.CategoryRule, 0, n-1)
	without = append(without, cloned.CategoryRules[:req.From]...)
	without = append(without, cloned.CategoryRules[req.From+1:]...)
	ordered := make([]models.CategoryRule, 0, n)
	ordered = append(ordered, without[:req.To]...)
	ordered = append(ordered, rule)
	ordered = append(ordered, without[req.To:]...)
	cloned.CategoryRules = ordered

	if err := config.ValidateRules(cloned); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.saveAndReloadRules(cloned); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.writeRules(w, http.StatusOK, map[string]any{})
}

func (s *Server) handleRuleItem(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("индекс правила должен быть числом"))
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rules := s.dispatcher.Rules
	if rules == nil || idx < 0 || idx >= len(rules.CategoryRules) {
		writeError(w, http.StatusNotFound, errors.New("правило не найдено"))
		return
	}

	cloned := cloneRules(rules)
	switch r.Method {
	case http.MethodPut:
		var req struct {
			Rule models.CategoryRule `json:"rule"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		rule, err := normalizeAndValidateRule(req.Rule)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		cloned.CategoryRules[idx] = rule
		if err := config.ValidateRules(cloned); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if err := s.saveAndReloadRules(cloned); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.writeRules(w, http.StatusOK, map[string]any{"index": idx, "rule": rule})
	case http.MethodDelete:
		remaining := make([]models.CategoryRule, 0, len(cloned.CategoryRules)-1)
		remaining = append(remaining, cloned.CategoryRules[:idx]...)
		remaining = append(remaining, cloned.CategoryRules[idx+1:]...)
		cloned.CategoryRules = remaining
		if err := s.saveAndReloadRules(cloned); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.writeRules(w, http.StatusOK, map[string]any{"deleted": idx})
	default:
		w.Header().Set("Allow", http.MethodPut+", "+http.MethodDelete)
		writeError(w, http.StatusMethodNotAllowed, errors.New("требуется PUT или DELETE"))
	}
}
