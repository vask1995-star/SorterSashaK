package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// padMarkerPattern keeps a bare pad number from being trusted in free text
// unless the document explicitly talks about a pad or well.
var padMarkerPattern = regexp.MustCompile(`(?i)(куст|скв|well|pad)`)

// deleteByRule removes obsolete files inside allowedRoot instead of filing them.
func deleteByRule(filePath, fileName, allowedRoot string, dryRun bool) models.DispatchResult {
	res := models.DispatchResult{FileName: fileName, SourcePath: filePath}
	if allowedRoot == "" {
		res.Status, res.Message = statusError, "удаление по правилу запрещено без разрешённого каталога"
		return res
	}
	if err := CheckSourceFileSafe(allowedRoot, filePath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if dryRun {
		res.Status = statusDryRun
		res.Message = "[УДАЛЕНИЕ ПО ПРАВИЛУ] " + fileName
		return res
	}
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.Status = statusDeleted
	res.Message = "[УДАЛЁН ПО ПРАВИЛУ] " + fileName
	return res
}

// entityFromContent recovers pad/well from PDF, Excel or MSG body text when
// the name carries none. A bare pad needs an explicit pad/well marker.
func entityFromContent(filePath string, activePads []string) (string, string) {
	text := documentText(filePath)
	if text == "" {
		return "", ""
	}
	pad, well := parser.ExtractPadAndWellFromText(text, activePads)
	if well != "" {
		return pad, well
	}
	if pad != "" && padMarkerPattern.MatchString(text) {
		return pad, ""
	}
	return "", ""
}

// lastWellFromFile returns the well named last in a spreadsheet or PDF body,
// which is the newest row of a cumulative journal like a bit record.
func (d *Dispatcher) lastWellFromFile(filePath, pad string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".xls", ".xlsx", ".xlsm", ".pdf":
		well := parser.ExtractLastWellForPad(documentText(filePath), pad)
		if well == "" {
			return ""
		}
		if _, resolved, _, ok := d.ResolveWell(pad, well); ok {
			return resolved
		}
	}
	return ""
}

func documentText(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".pdf":
		return parser.ExtractPDFText(filePath)
	case ".xlsx", ".xlsm":
		text, err := parser.ExtractXLSXText(filePath)
		if err == nil {
			return text
		}
	case ".xls":
		text, err := parser.ExtractXLSText(filePath)
		if err == nil {
			return text
		}
	case ".msg":
		text, err := parser.ExtractMSGText(filePath)
		if err == nil {
			return text
		}
	case ".zip":
		text, err := parser.ExtractZIPText(filePath)
		if err == nil {
			return text
		}
	}
	return ""
}

func (d *Dispatcher) commitDispatchMove(filePath, incomingDir, srcRoot, destDir, destRoot, note string, replacing, isQuarantine bool, res models.DispatchResult) models.DispatchResult {
	if _, err := SafeMkdirAll(destRoot, destDir); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if err := CheckSourceFileSafe(srcRoot, filePath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if _, err := ValidatePathWithinRoot(destRoot, res.TargetPath, false); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	backupPath := ""
	if replacing && d.Undo != nil {
		backup, err := d.Undo.Backup(res.TargetPath, incomingDir)
		if err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
		backupPath = backup
	}
	if replacing {
		if err := overwriteFile(filePath, res.TargetPath); err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
		res.Message = withNote(note, "[ЗАМЕНЁН] "+res.TargetPath)
	} else if err := moveFile(filePath, res.TargetPath); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.Status = statusMoved
	if isQuarantine {
		res.Status = statusQuarantine
	}
	if d.Undo != nil {
		d.Undo.Add(UndoRecord{Src: filePath, Dst: res.TargetPath, BackupPath: backupPath, Action: "move"})
	}
	return res
}
