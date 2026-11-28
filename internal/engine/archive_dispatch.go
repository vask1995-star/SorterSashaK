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
	parentDir, _ := d.ResolveDestinationDir(incomingDir, pad, well, sub)
	targetDir := filepath.Join(parentDir, cleanArchiveName(base))
	res.TargetPath = filepath.Join(filepath.Dir(src), processedArchivesDir, base)

	if dryRun {
		res.Status = statusDryRun
		res.Message = fmt.Sprintf("[Inventory -> %s] %s", targetDir, base)
		return res
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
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
// every entry through the normal engine, then archives the source file.
func (d *Dispatcher) processArchiveFile(src, incomingDir string, dryRun bool) models.DispatchResult {
	base := filepath.Base(src)
	res := models.DispatchResult{FileName: base, SourcePath: src, WellID: "Архив"}
	tmp, err := os.MkdirTemp("", "sorter-archive-")
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	defer os.RemoveAll(tmp)

	files, err := parser.ExtractArchive(src, tmp)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}

	inner := make([]models.DispatchResult, 0, len(files))
	for _, file := range files {
		if strings.HasPrefix(filepath.Base(file), ".") {
			continue
		}
		inner = append(inner, d.processFile(file, incomingDir, dryRun, base))
	}
	res = archiveSummary(res, base, inner)
	if len(inner) > 0 && inner[0].WellID != "" && inner[0].WellID != "Unknown" {
		res.WellID = inner[0].WellID
	}

	destDir := filepath.Join(filepath.Dir(src), processedArchivesDir)
	res.TargetPath = filepath.Join(destDir, base)
	if dryRun {
		res.Status = statusDryRun
		return res
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if err := overwriteFile(src, res.TargetPath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.Status = statusMoved
	if d.Undo != nil {
		d.Undo.Add(UndoRecord{Src: src, Dst: res.TargetPath, Action: "move"})
	}
	return res
}

func archiveSummary(res models.DispatchResult, base string, inner []models.DispatchResult) models.DispatchResult {
	routed, failed := 0, 0
	for _, item := range inner {
		switch item.Status {
		case statusMoved, statusSkipped, statusQuarantine, statusDryRun:
			routed++
		case statusError:
			failed++
		}
	}
	res.Message = fmt.Sprintf("[Архив распакован: %d файлов -> %d маршрутов", len(inner), routed)
	if failed > 0 {
		res.Message += fmt.Sprintf(", ошибок: %d", failed)
	}
	res.Message += "] " + base
	return res
}
