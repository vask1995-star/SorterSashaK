package engine

import (
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// isChecklistNestedArchive reports a nested .zip that belongs to Cheklist & HMS.
func (d *Dispatcher) isChecklistNestedArchive(path string) bool {
	name := filepath.Base(path)
	if strings.ToLower(filepath.Ext(name)) != ".zip" {
		return false
	}
	sub, _, _, _ := ClassifyFileRule(name, d.Rules.CategoryRules)
	lower := strings.ToLower(sub)
	return strings.Contains(lower, "cheklist") || strings.Contains(lower, "checklist")
}

// processNestedChecklistArchive extracts a nested QHSE/Check List zip via an
// isolated staging directory into 16 Cheklist & HMS/<run>/, respecting Overwrite.
func (d *Dispatcher) processNestedChecklistArchive(src, incomingDir, inheritName string, dryRun bool) []models.DispatchResult {
	name := filepath.Base(src)
	runHint := parser.ExtractRun(inheritName)
	sub, _, _, _ := ClassifyFileRuleWithRun(name, d.Rules.CategoryRules, runHint)
	rule := findRule(name, d.Rules.CategoryRules)
	overwrite := rule != nil && rule.Overwrite

	pad, well := parser.ExtractPadAndWell(name, d.Rules.ActivePads)
	if pad == "" && well == "" {
		pad, well = parser.ExtractPadAndWell(inheritName, d.Rules.ActivePads)
	}
	wellForLookup := well
	if well != "" {
		if _, resolved, _, ok := d.ResolveWell(pad, well); ok {
			wellForLookup = resolved
		}
	}
	destDir, quarantine, err := d.resolveDestinationDirChecked(incomingDir, pad, wellForLookup, sub)
	if err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	destRoot := d.wellRootFor(destDir)
	if quarantine {
		destRoot = incomingDir
	}

	entries, err := parser.ListArchiveEntries(src)
	if err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	if dryRun || len(entries) == 0 {
		return dryRunNestedRows(name, src, displayWellID(pad, wellForLookup), destDir, entries, overwrite)
	}

	stageDir, err := os.MkdirTemp("", "sorter-qhse-stage-")
	if err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	defer os.RemoveAll(stageDir)

	extracted, err := parser.ExtractArchive(src, stageDir)
	if err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	if _, err := SafeMkdirAll(destRoot, destDir); err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	if d.Undo != nil {
		d.Undo.SetRoots(d.BaseRoot, incomingDir)
	}
	return d.placeNestedEntries(name, src, displayWellID(pad, wellForLookup), stageDir, destDir, destRoot, incomingDir, extracted, overwrite, quarantine)
}

func dryRunNestedRows(name, src, wellID, destDir string, entries []string, overwrite bool) []models.DispatchResult {
	rows := make([]models.DispatchResult, 0, len(entries))
	for _, entry := range entries {
		target := filepath.Join(destDir, filepath.FromSlash(entry))
		msg := "→ " + target
		if _, err := os.Lstat(target); err == nil {
			if overwrite {
				msg = "[ЗАМЕНА СУЩЕСТВУЮЩЕГО] -> " + target
			} else {
				msg = "[ПРОПУЩЕН: ФАЙЛ УЖЕ СУЩЕСТВУЕТ] " + target
			}
		}
		rows = append(rows, models.DispatchResult{
			FileName:   name + " :: " + entry,
			SourcePath: src,
			WellID:     wellID,
			TargetPath: target,
			Status:     statusDryRun,
			Message:    msg,
		})
	}
	return rows
}

func (d *Dispatcher) placeNestedEntries(name, src, wellID, stageDir, destDir, destRoot, incomingDir string, extracted []string, overwrite, quarantine bool) []models.DispatchResult {
	rows := make([]models.DispatchResult, 0, len(extracted))
	for _, staged := range extracted {
		rel, err := filepath.Rel(stageDir, staged)
		if err != nil {
			rows = append(rows, models.DispatchResult{FileName: name, SourcePath: src, WellID: wellID, Status: statusError, Message: err.Error()})
			continue
		}
		target := filepath.Join(destDir, rel)
		row := models.DispatchResult{
			FileName:   name + " :: " + filepath.ToSlash(rel),
			SourcePath: src,
			WellID:     wellID,
			TargetPath: target,
		}
		if _, err := ValidatePathWithinRoot(destRoot, target, false); err != nil {
			row.Status, row.Message = statusError, err.Error()
			rows = append(rows, row)
			continue
		}
		if _, err := os.Lstat(target); err == nil {
			if !overwrite {
				row.Status = statusSkipped
				row.Message = "[ПРОПУЩЕН: ФАЙЛ УЖЕ СУЩЕСТВУЕТ] " + target
				rows = append(rows, row)
				continue
			}
			backupPath := ""
			if d.Undo != nil {
				if backupPath, err = d.Undo.Backup(target, incomingDir); err != nil {
					row.Status, row.Message = statusError, err.Error()
					rows = append(rows, row)
					continue
				}
			}
			if err := overwriteFile(staged, target); err != nil {
				row.Status, row.Message = statusError, err.Error()
				rows = append(rows, row)
				continue
			}
			if d.Undo != nil {
				d.Undo.Add(UndoRecord{Dst: target, BackupPath: backupPath, Action: "delete"})
			}
			row.Status = statusMoved
			row.Message = "[ЗАМЕНЁН] " + target
			rows = append(rows, row)
			continue
		} else if !os.IsNotExist(err) {
			row.Status, row.Message = statusError, err.Error()
			rows = append(rows, row)
			continue
		}
		if _, err := SafeMkdirAll(destRoot, filepath.Dir(target)); err != nil {
			row.Status, row.Message = statusError, err.Error()
			rows = append(rows, row)
			continue
		}
		if err := moveFile(staged, target); err != nil {
			row.Status, row.Message = statusError, err.Error()
			rows = append(rows, row)
			continue
		}
		if d.Undo != nil {
			d.Undo.Add(UndoRecord{Dst: target, Action: "delete"})
		}
		row.Status = statusMoved
		if quarantine {
			row.Status = statusQuarantine
		}
		row.Message = "→ " + target
		rows = append(rows, row)
	}
	return rows
}
