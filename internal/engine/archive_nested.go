package engine

import (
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

// processNestedChecklistArchive extracts a nested QHSE/Check List zip directly
// into 16 Cheklist & HMS/<run>/ so every inner JSA form is visible to Run Audit.
func (d *Dispatcher) processNestedChecklistArchive(src, incomingDir, inheritName string, dryRun bool) []models.DispatchResult {
	name := filepath.Base(src)
	runHint := parser.ExtractRun(inheritName)
	sub, _, _, _ := ClassifyFileRuleWithRun(name, d.Rules.CategoryRules, runHint)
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
	rows := make([]models.DispatchResult, 0, len(entries))
	for _, entry := range entries {
		target := filepath.Join(destDir, filepath.FromSlash(entry))
		row := models.DispatchResult{
			FileName:   name + " :: " + entry,
			SourcePath: src,
			WellID:     displayWellID(pad, wellForLookup),
			TargetPath: target,
			Message:    "→ " + target,
		}
		row.Status = statusDryRun
		if !dryRun {
			row.Status = statusMoved
			if quarantine {
				row.Status = statusQuarantine
			}
		}
		rows = append(rows, row)
	}
	if dryRun || len(entries) == 0 {
		return rows
	}
	if _, err := SafeMkdirAll(destRoot, destDir); err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	if _, err := parser.ExtractArchive(src, destDir); err != nil {
		return []models.DispatchResult{{FileName: name, SourcePath: src, Status: statusError, Message: err.Error()}}
	}
	if d.Undo != nil {
		for _, entry := range entries {
			d.Undo.Add(UndoRecord{Dst: filepath.Join(destDir, filepath.FromSlash(entry)), Action: "delete"})
		}
	}
	return rows
}
