package web

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/engine"
	"drilling-dispatcher/internal/models"
)

type quarantineResolveRequest struct {
	FilePath   string               `json:"file_path"`
	WellKey    string               `json:"well_key"`
	RuleIndex  int                  `json:"rule_index"`
	AddKeyword string               `json:"add_keyword"`
	NewRule    *models.CategoryRule `json:"new_rule,omitempty"`
	Position   string               `json:"position,omitempty"`
}

// handleQuarantineResolve files a quarantined document into a well folder (or
// deletes it for Delete rules), records Undo, and persists optional rules.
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

	if strings.TrimSpace(req.FilePath) == "" {
		writeError(w, http.StatusBadRequest, errors.New("не указан путь файла"))
		return
	}
	incomingRoot, err := s.resolveQuarantineRoot(req.FilePath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	baseName := filepath.Base(req.FilePath)
	if err := engine.ValidateSafeSegment(baseName); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var rule models.CategoryRule
	var pending *models.RulesConfig
	ruleIndex := req.RuleIndex
	if req.NewRule != nil {
		rule, err = normalizeAndValidateRule(*req.NewRule)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		pending = cloneRules(s.dispatcher.Rules)
		pending.CategoryRules, ruleIndex = insertRule(pending.CategoryRules, rule, req.Position)
		if err := config.ValidateRules(pending); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	} else {
		rules := s.dispatcher.Rules
		if rules == nil || req.RuleIndex < 0 || req.RuleIndex >= len(rules.CategoryRules) {
			writeError(w, http.StatusBadRequest, errors.New("выберите правило из rules.json"))
			return
		}
		rule = rules.CategoryRules[req.RuleIndex]
	}

	targetPath, deleted, status, err := s.applyRuleToFile(rule, req.FilePath, req.WellKey, incomingRoot, baseName)
	if err != nil {
		writeError(w, status, err)
		return
	}

	if pending != nil {
		if err := s.saveAndReloadRules(pending); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "target_path": targetPath, "deleted": deleted, "well": req.WellKey,
			"rule": rule.Name, "rule_index": ruleIndex,
			"rules": s.dispatcher.Rules.CategoryRules, "rules_count": s.rulesCount,
		})
		return
	}

	if err := s.persistQuarantineKeyword(req.RuleIndex, req.AddKeyword); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	response := map[string]any{"ok": true, "rule": rule.Name, "rules_count": s.rulesCount}
	if deleted {
		response["deleted"] = true
	} else {
		response["target_path"] = targetPath
		response["well"] = req.WellKey
	}
	writeJSON(w, http.StatusOK, response)
}

// applyRuleToFile deletes or moves the quarantined file and records Undo.
// A zero status means success; otherwise it is the HTTP status to report.
func (s *Server) applyRuleToFile(rule models.CategoryRule, filePath, wellKey, incomingRoot, baseName string) (string, bool, int, error) {
	if rule.Delete {
		if err := os.Remove(filePath); err != nil {
			return "", false, http.StatusInternalServerError, err
		}
		return "", true, 0, nil
	}

	wellPath, ok := s.dispatcher.WellPath(wellKey)
	if !ok {
		return "", false, http.StatusBadRequest, errors.New("скважина не найдена: " + wellKey)
	}
	wellRoot := s.dispatcher.BaseRoot
	if wellRoot == "" {
		wellRoot = wellPath
	}
	sub := resolveRuleFolder(rule.TargetSubfolder, baseName)
	if sub != "" {
		if err := engine.ValidateRelativeSubpath(sub); err != nil {
			return "", false, http.StatusBadRequest, err
		}
	}
	targetDir := filepath.Join(wellPath, filepath.FromSlash(sub))
	if _, err := engine.SafeMkdirAll(wellRoot, targetDir); err != nil {
		return "", false, http.StatusBadRequest, err
	}

	var targetPath, backupPath string
	if rule.Overwrite {
		targetPath = filepath.Join(targetDir, baseName)
		if _, err := engine.ValidatePathWithinRoot(wellRoot, targetPath, false); err != nil {
			return "", false, http.StatusBadRequest, err
		}
		switch _, statErr := os.Lstat(targetPath); {
		case statErr == nil:
			rec := engine.NewUndoRecorder()
			var err error
			if backupPath, err = rec.Backup(targetPath, incomingRoot); err != nil {
				return "", false, http.StatusInternalServerError, err
			}
			if err := engine.OverwriteFile(filePath, targetPath); err != nil {
				return "", false, http.StatusInternalServerError, err
			}
		case os.IsNotExist(statErr):
			if err := engine.MoveFile(filePath, targetPath); err != nil {
				return "", false, http.StatusInternalServerError, err
			}
		default:
			return "", false, http.StatusInternalServerError, statErr
		}
	} else {
		targetPath = engine.ResolveTargetFilename(baseName, targetDir, false)
		if _, err := engine.ValidatePathWithinRoot(wellRoot, targetPath, false); err != nil {
			return "", false, http.StatusBadRequest, err
		}
		if !samePath(filePath, targetPath) {
			if err := engine.MoveFile(filePath, targetPath); err != nil {
				return "", false, http.StatusInternalServerError, err
			}
		}
	}

	if err := s.appendQuarantineUndo(wellRoot, incomingRoot, engine.UndoRecord{
		Src: filePath, Dst: targetPath, BackupPath: backupPath, Action: "move",
	}); err != nil {
		return "", false, http.StatusInternalServerError, err
	}
	return targetPath, false, 0, nil
}

func (s *Server) resolveQuarantineRoot(filePath string) (string, error) {
	if s.settings != nil && strings.TrimSpace(s.settings.LastIncomingDir) != "" {
		root := s.settings.LastIncomingDir
		if err := engine.CheckSourceFileSafe(root, filePath); err != nil {
			return "", errors.New("файл вне разрешённого входящего каталога: " + err.Error())
		}
		return root, nil
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return "", err
	}
	if s.settings != nil && strings.TrimSpace(s.settings.BaseWellsRoot) != "" {
		if _, err := engine.ValidatePathWithinRoot(s.settings.BaseWellsRoot, abs, true); err == nil {
			return "", errors.New("файл карантина не может находиться в каталоге скважин")
		}
	}
	for cur := filepath.Dir(abs); cur != filepath.Dir(cur); cur = filepath.Dir(cur) {
		if strings.EqualFold(filepath.Base(cur), "_UNRESOLVED") {
			root := filepath.Dir(cur)
			if err := engine.CheckSourceFileSafe(root, abs); err != nil {
				return "", err
			}
			return root, nil
		}
	}
	return "", errors.New("укажите входящий каталог перед разбором карантина")
}

func (s *Server) appendQuarantineUndo(baseRoot, incomingRoot string, rec engine.UndoRecord) error {
	manifest, err := engine.LoadLastRun(s.lastRunPath)
	if err != nil || manifest == nil {
		recorder := engine.NewUndoRecorder()
		recorder.SetRoots(baseRoot, incomingRoot)
		recorder.Add(rec)
		return engine.SaveLastRun(s.lastRunPath, recorder.Manifest())
	}
	if manifest.BaseRoot == "" {
		manifest.BaseRoot = baseRoot
	}
	if manifest.IncomingDir == "" {
		manifest.IncomingDir = incomingRoot
	}
	manifest.Records = append(manifest.Records, rec)
	return engine.SaveLastRun(s.lastRunPath, *manifest)
}

func (s *Server) persistQuarantineKeyword(ruleIdx int, addKeyword string) error {
	keyword := strings.ToLower(strings.TrimSpace(addKeyword))
	if keyword == "" {
		return nil
	}
	cloned := cloneRules(s.dispatcher.Rules)
	cloned.CategoryRules[ruleIdx].Keywords = appendKeyword(cloned.CategoryRules[ruleIdx].Keywords, keyword)
	return s.saveAndReloadRules(cloned)
}
