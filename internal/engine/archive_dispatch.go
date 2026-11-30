package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// ProcessedArchivesDir stores source archives after their payload was routed.
const processedArchivesDir = "_PROCESSED_ARCHIVES"

// wsArchivePrefix strips the Outlook "=WS_#<id>-" prefix from archive names.
var wsArchivePrefix = regexp.MustCompile(`(?i)^=WS_#\d+-`)

// cleanArchiveName derives the target subfolder from an archive filename.
func cleanArchiveName(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	cleaned := strings.TrimSpace(wsArchivePrefix.ReplaceAllString(base, ""))
	cleaned = strings.TrimSpace(strings.TrimRight(cleaned, "="))
	if cleaned == "" {
		return base
	}
	return cleaned
}

// processNamedArchive unpacks an inventory archive straight into
// <target>/<cleanName>/ without re-routing the entries individually, then
// archives the source file next to the incoming folder.
func (d *Dispatcher) processNamedArchive(src, incomingDir, pad, well, sub string, dryRun bool) models.DispatchResult {
	base := filepath.Base(src)
	res := models.DispatchResult{FileName: base, SourcePath: src, WellID: displayWellID(pad, well)}
	parentDir, isQuarantine, err := d.resolveDestinationDirChecked(incomingDir, pad, well, sub)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	cleanName := cleanArchiveName(base)
	if err := ValidateSafeSegment(cleanName); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	targetDir := filepath.Join(parentDir, cleanName)
	destRoot := d.wellRootFor(targetDir)
	if isQuarantine {
		destRoot = incomingDir
	}
	if _, err := ValidatePathWithinRoot(destRoot, targetDir, false); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.TargetPath = filepath.Join(filepath.Dir(src), processedArchivesDir, base)

	if dryRun {
		res.Status = statusDryRun
		res.Message = fmt.Sprintf("[Inventory -> %s] %s", targetDir, base)
		return res
	}
	if _, err := SafeMkdirAll(destRoot, targetDir); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	files, err := parser.ExtractArchive(src, targetDir)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if err := os.MkdirAll(filepath.Dir(res.TargetPath), 0o755); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if err := overwriteFile(src, res.TargetPath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.Status = statusMoved
	res.Message = fmt.Sprintf("[Inventory -> %s (%d файлов)] %s", targetDir, len(files), base)
	if d.Undo != nil {
		d.Undo.Add(UndoRecord{Src: src, Dst: res.TargetPath, Action: "move"})
	}
	return res
}

// isDedicatedArchiveRule reports rules that file an archive as a whole
// (Check List and INSITE_NI / Reliability exports).
func isDedicatedArchiveRule(rule *models.CategoryRule) bool {
	if rule == nil {
		return false
	}
	name := strings.ToLower(rule.Name)
	return strings.Contains(name, "cheklist") || strings.Contains(name, "checklist") ||
		strings.Contains(name, "reliab")
}

// processArchiveFile unpacks a field report archive into a temp folder, routes
// every entry through the normal engine and returns one row per inner file plus
// the archive summary as the final row.
func (d *Dispatcher) processArchiveFile(src, incomingDir string, dryRun bool) []models.DispatchResult {
	base := filepath.Base(src)
	res := models.DispatchResult{FileName: base, SourcePath: src, WellID: "Архив"}
	tmp, err := os.MkdirTemp("", "sorter-archive-")
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return []models.DispatchResult{res}
	}
	defer os.RemoveAll(tmp)

	files, err := parser.ExtractArchive(src, tmp)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return []models.DispatchResult{res}
	}
	inheritName := archiveInheritName(base, files, d.Rules.ActivePads)

	if d.Undo != nil && !dryRun {
		d.Undo.SetRoots(d.BaseRoot, incomingDir)
	}
	rows := make([]models.DispatchResult, 0, len(files)+1)
	for _, file := range files {
		if strings.HasPrefix(filepath.Base(file), ".") {
			continue
		}
		start := d.undoLen()
		var produced []models.DispatchResult
		if d.isChecklistNestedArchive(file) {
			produced = d.processNestedChecklistArchive(file, incomingDir, inheritName, dryRun)
		} else {
			produced = []models.DispatchResult{d.processFileWithRoot(file, incomingDir, tmp, dryRun, inheritName)}
		}
		d.markArchiveArtifacts(start)
		for _, row := range produced {
			rows = append(rows, decorateArchiveRow(base, row))
		}
	}
	res = archiveSummary(res, base, rows)
	res.WellID = archiveWellID(rows)

	destDir := filepath.Join(filepath.Dir(src), processedArchivesDir)
	res.TargetPath = filepath.Join(destDir, base)
	if dryRun {
		res.Status = statusDryRun
		return append(rows, res)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return append(rows, res)
	}
	if err := overwriteFile(src, res.TargetPath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return append(rows, res)
	}
	res.Status = statusMoved
	if d.Undo != nil {
		d.Undo.Add(UndoRecord{Src: src, Dst: res.TargetPath, Action: "move"})
	}
	return append(rows, res)
}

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
