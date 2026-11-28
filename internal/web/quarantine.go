package web

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/engine"
	"drilling-dispatcher/internal/parser"
)

type quarantineResolveRequest struct {
	FilePath   string `json:"file_path"`
	WellKey    string `json:"well_key"`
	RuleIndex  int    `json:"rule_index"`
	AddKeyword string `json:"add_keyword"`
}

// handleQuarantineResolve files a quarantined document into a well folder and
// optionally teaches the chosen rule a new keyword.
func (s *Server) handleQuarantineResolve(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) {
		return
	}
	var req quarantineResolveRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if req.FilePath == "" {
		writeError(w, http.StatusBadRequest, errors.New("не указан путь файла"))
		return
	}
	rules := s.dispatcher.Rules
	if rules == nil || req.RuleIndex < 0 || req.RuleIndex >= len(rules.CategoryRules) {
		writeError(w, http.StatusBadRequest, errors.New("выберите правило из rules.json"))
		return
	}
	rule := &rules.CategoryRules[req.RuleIndex]
	wellPath, ok := s.dispatcher.WellPath(req.WellKey)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("скважина не найдена: "+req.WellKey))
		return
	}
	if info, err := os.Stat(req.FilePath); err != nil || info.IsDir() {
		writeError(w, http.StatusBadRequest, errors.New("файл уже перемещён или недоступен"))
		return
	}

	targetDir := filepath.Join(wellPath, resolveRuleFolder(rule.TargetSubfolder, filepath.Base(req.FilePath)))
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	targetPath := engine.ResolveTargetFilename(filepath.Base(req.FilePath), targetDir, false)
	if !samePath(req.FilePath, targetPath) {
		if err := engine.MoveFile(req.FilePath, targetPath); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}

	if keyword := strings.ToLower(strings.TrimSpace(req.AddKeyword)); keyword != "" {
		rule.Keywords = appendKeyword(rule.Keywords, keyword)
		if err := config.SaveRules(s.rulesPath, rules); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		reloaded, err := config.LoadRules(s.rulesPath)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.dispatcher.Rules = reloaded
		s.rulesCount = len(reloaded.CategoryRules)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"target_path": targetPath,
		"well":        req.WellKey,
		"rule":        rule.Name,
		"rules_count": s.rulesCount,
	})
}

func resolveRuleFolder(sub, fileName string) string {
	sub = strings.TrimSpace(sub)
	if sub == "" || sub == "_UNCLASSIFIED" {
		return ""
	}
	run := parser.ExtractRun(fileName)
	segments := strings.Split(sub, "/")
	kept := make([]string, 0, len(segments))
	for _, segment := range segments {
		if strings.Contains(segment, "{run}") {
			if run == "" {
				continue
			}
			segment = strings.ReplaceAll(segment, "{run}", run)
		}
		if segment = strings.TrimSpace(segment); segment != "" {
			kept = append(kept, segment)
		}
	}
	return filepath.FromSlash(strings.Join(kept, "/"))
}

func appendKeyword(existing []string, keyword string) []string {
	for _, item := range existing {
		if strings.EqualFold(strings.TrimSpace(item), keyword) {
			return existing
		}
	}
	return append(existing, keyword)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
