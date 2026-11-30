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

// cleanArchiveName derives a safe target subfolder from an archive filename.
func cleanArchiveName(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	cleaned := strings.TrimSpace(wsArchivePrefix.ReplaceAllString(base, ""))
	cleaned = strings.TrimSpace(strings.TrimRight(cleaned, "="))
	if cleaned == "" || ValidateSafeSegment(cleaned) != nil {
		return ""
	}
	return cleaned
}

// processNamedArchive unpacks an inventory archive via an isolated staging dir into
// <target>/<cleanName>/ without silently overwriting existing files.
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
		res.Status, res.Message = statusError, fmt.Errorf("небезопасное имя архива %q: %w", base, err).Error()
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
	res.TargetPath = archiveProcessedPath(src)

	if dryRun {
		res.Status = statusDryRun
		res.Message = fmt.Sprintf("[Inventory -> %s] %s", targetDir, base)
		return res
	}
	if d.Undo != nil {
		d.Undo.SetRoots(d.BaseRoot, incomingDir)
	}
	rule := findRule(base, d.Rules.CategoryRules)
	overwrite := rule != nil && rule.Overwrite

	stageDir, err := os.MkdirTemp("", "sorter-inv-stage-")
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	defer os.RemoveAll(stageDir)

	files, err := parser.ExtractArchive(src, stageDir)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if _, err := SafeMkdirAll(destRoot, targetDir); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}

	movedCount, skippedCount, err := d.placeStagedInventory(stageDir, targetDir, destRoot, incomingDir, files, overwrite)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	archivedPath, err := moveArchiveToProcessed(src, d.Undo)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.TargetPath = archivedPath
	res.Status = statusMoved
	res.Message = fmt.Sprintf("[Inventory -> %s (%d файлов)] %s", targetDir, movedCount, base)
	if skippedCount > 0 {
		res.Message = fmt.Sprintf("[Inventory -> %s (%d файлов, пропущено: %d)] %s", targetDir, movedCount, skippedCount, base)
	}
	return res
}

func (d *Dispatcher) placeStagedInventory(stageDir, targetDir, destRoot, incomingDir string, files []string, overwrite bool) (int, int, error) {
	moved, skipped := 0, 0
	for _, staged := range files {
		rel, err := filepath.Rel(stageDir, staged)
		if err != nil {
			return moved, skipped, err
		}
		dst := filepath.Join(targetDir, rel)
		if _, err := ValidatePathWithinRoot(destRoot, dst, false); err != nil {
			return moved, skipped, err
		}
		if _, err := os.Lstat(dst); err == nil {
			if !overwrite {
				skipped++
				continue
			}
			if _, err := SafeMkdirAll(destRoot, filepath.Dir(dst)); err != nil {
				return moved, skipped, err
			}
			backupPath := ""
			if d.Undo != nil {
				if backupPath, err = d.Undo.Backup(dst, incomingDir); err != nil {
					return moved, skipped, err
				}
			}
			if err := overwriteFile(staged, dst); err != nil {
				return moved, skipped, err
			}
			if d.Undo != nil {
				d.Undo.Add(UndoRecord{Dst: dst, BackupPath: backupPath, Action: "delete"})
			}
			moved++
			continue
		} else if !os.IsNotExist(err) {
			return moved, skipped, err
		}
		if _, err := SafeMkdirAll(destRoot, filepath.Dir(dst)); err != nil {
			return moved, skipped, err
		}
		if err := moveFile(staged, dst); err != nil {
			return moved, skipped, err
		}
		if d.Undo != nil {
			d.Undo.Add(UndoRecord{Dst: dst, Action: "delete"})
		}
		moved++
	}
	return moved, skipped, nil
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
	res.TargetPath = archiveProcessedPath(src)
	if dryRun {
		res.Status = statusDryRun
		return append(rows, res)
	}
	archivedPath, err := moveArchiveToProcessed(src, d.Undo)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return append(rows, res)
	}
	res.TargetPath = archivedPath
	res.Status = statusMoved
	return append(rows, res)
}

func archiveProcessedPath(src string) string {
	dir := filepath.Join(filepath.Dir(src), processedArchivesDir)
	base := filepath.Base(src)
	target := filepath.Join(dir, base)
	if _, err := os.Lstat(target); err == nil {
		return ResolveTargetFilename(base, dir, false)
	}
	return target
}

func moveArchiveToProcessed(src string, undo *UndoRecorder) (string, error) {
	parent := filepath.Dir(src)
	destDir := filepath.Join(parent, processedArchivesDir)
	if _, err := SafeMkdirAll(parent, destDir); err != nil {
		return "", err
	}
	target := archiveProcessedPath(src)
	if _, err := ValidatePathWithinRoot(parent, target, false); err != nil {
		return "", err
	}
	if err := moveFile(src, target); err != nil {
		return "", err
	}
	if undo != nil {
		undo.Add(UndoRecord{Src: src, Dst: target, Action: "move"})
	}
	return target, nil
}
