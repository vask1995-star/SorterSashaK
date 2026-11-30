package engine

import (
	"fmt"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// archiveInheritName appends a sibling inner name when the archive itself has
// no well ID, so orphan entries inherit "[217-07] Run 100" from their siblings.
func archiveInheritName(base string, files []string, activePads []string) string {
	if pad, well := parser.ExtractPadAndWell(base, activePads); well != "" || pad == "" {
		return base
	}
	fallback := ""
	for _, file := range files {
		name := filepath.Base(file)
		pad, well := parser.ExtractPadAndWell(name, activePads)
		if well != "" {
			return base + " " + name
		}
		if fallback == "" && pad != "" {
			fallback = name
		}
	}
	if fallback != "" {
		return base + " " + fallback
	}
	return base
}

func archiveWellID(rows []models.DispatchResult) string {
	for _, row := range rows {
		if row.WellID != "" && row.WellID != "Архив" && row.WellID != "Unknown" {
			return row.WellID
		}
	}
	return "Архив"
}

func decorateArchiveRow(base string, row models.DispatchResult) models.DispatchResult {
	row.FileName = base + " :: " + row.FileName
	if row.TargetPath != "" && !strings.Contains(row.Message, row.TargetPath) {
		row.Message = withNote(row.Message, "→ "+row.TargetPath)
	}
	return row
}

func (d *Dispatcher) undoLen() int {
	if d.Undo == nil {
		return 0
	}
	return len(d.Undo.Records)
}

// markArchiveArtifacts converts moves of extracted temp files into delete-on-
// undo records so a rollback removes them instead of recreating temp paths.
func (d *Dispatcher) markArchiveArtifacts(start int) {
	if d.Undo == nil {
		return
	}
	for i := start; i < len(d.Undo.Records); i++ {
		d.Undo.Records[i].Src = ""
		d.Undo.Records[i].Action = "delete"
	}
}

func isQuarantineResult(item models.DispatchResult) bool {
	return item.Status == statusQuarantine || strings.Contains(item.TargetPath, "_UNRESOLVED")
}

func archiveSummary(res models.DispatchResult, base string, rows []models.DispatchResult) models.DispatchResult {
	routed, duplicates, quarantine, failed := 0, 0, 0, 0
	for _, item := range rows {
		switch {
		case isQuarantineResult(item):
			quarantine++
		case item.Status == statusMoved || item.Status == statusDryRun:
			routed++
		case item.Status == statusSkipped || item.Status == statusDeleted:
			duplicates++
		case item.Status == statusError:
			failed++
		}
	}
	res.Message = fmt.Sprintf("[Архив: %d файлов -> %d в Nextcloud, %d дубл., %d в карантин",
		len(rows), routed, duplicates, quarantine)
	if failed > 0 {
		res.Message += fmt.Sprintf(", ошибок: %d", failed)
	}
	res.Message += "] " + base
	return res
}
