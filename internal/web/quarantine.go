package web

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/engine"
)

type quarantineResolveRequest struct {
	FilePath   string `json:"file_path"`
	WellKey    string `json:"well_key"`
	RuleIndex  int    `json:"rule_index"`
	AddKeyword string `json:"add_keyword"`
}

// handleQuarantineResolve files a quarantined document into a well folder (or
// deletes it for Delete rules), records Undo, and persists optional keywords.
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
	rules := s.dispatcher.Rules
	if rules == nil || req.RuleIndex < 0 || req.RuleIndex >= len(rules.CategoryRules) {
		writeError(w, http.StatusBadRequest, errors.New("выберите правило из rules.json"))
		return
	}
	rule := rules.CategoryRules[req.RuleIndex]
	baseName := filepath.Base(req.FilePath)
	if err := engine.ValidateSafeSegment(baseName); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	if rule.Delete {
		if err := os.Remove(req.FilePath); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if err := s.persistQuarantineKeyword(req.RuleIndex, req.AddKeyword); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "deleted": true, "rule": rule.Name, "rules_count": s.rulesCount,
		})
		return
	}

	wellPath, ok := s.dispatcher.WellPath(req.WellKey)
	if !ok {
		writeError(w, http.StatusBadRequest, errors.New("скважина не найдена: "+req.WellKey))
		return
	}
	wellRoot := s.dispatcher.BaseRoot
	if wellRoot == "" {
		wellRoot = wellPath
	}
	sub := resolveRuleFolder(rule.TargetSubfolder, baseName)
	if sub != "" {
		if err := engine.ValidateRelativeSubpath(sub); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	targetDir := filepath.Join(wellPath, filepath.FromSlash(sub))
	if _, err := engine.SafeMkdirAll(wellRoot, targetDir); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var targetPath, backupPath string
	if rule.Overwrite {
		targetPath = filepath.Join(targetDir, baseName)
		if _, err := engine.ValidatePathWithinRoot(wellRoot, targetPath, false); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if _, statErr := os.Lstat(targetPath); statErr == nil {
			rec := engine.NewUndoRecorder()
			if backupPath, err = rec.Backup(targetPath, incomingRoot); err != nil {
				writeError(w, http.StatusInternalServerError, err)
				return
			}
			if err := engine.OverwriteFile(req.FilePath, targetPath); err != nil {
				writeError(w, http.StatusInternalServerError, err)
				return
			}
		} else if os.IsNotExist(statErr) {
			if err := engine.MoveFile(req.FilePath, targetPath); err != nil {
				writeError(w, http.StatusInternalServerError, err)
				return
			}
		} else {
			writeError(w, http.StatusInternalServerError, statErr)
			return
		}
	} else {
		targetPath = engine.ResolveTargetFilename(baseName, targetDir, false)
		if _, err := engine.ValidatePathWithinRoot(wellRoot, targetPath, false); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if !samePath(req.FilePath, targetPath) {
			if err := engine.MoveFile(req.FilePath, targetPath); err != nil {
				writeError(w, http.StatusInternalServerError, err)
				return
			}
		}
	}

	if err := s.appendQuarantineUndo(wellRoot, incomingRoot, engine.UndoRecord{
		Src: req.FilePath, Dst: targetPath, BackupPath: backupPath, Action: "move",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.persistQuarantineKeyword(req.RuleIndex, req.AddKeyword); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "target_path": targetPath, "well": req.WellKey, "rule": rule.Name, "rules_count": s.rulesCount,
	})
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
	if err := config.SaveRules(s.rulesPath, cloned); err != nil {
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
