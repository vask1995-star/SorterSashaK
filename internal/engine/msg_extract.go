package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// processedMSGDir archives mails whose payload was unpacked into the tree.
const processedMSGDir = "_PROCESSED_MSG"

// extractMSGAttachments unpacks a Reliability mail into targetDir and archives
// the .msg itself, so well reports land in the folder instead of the mail.
func (d *Dispatcher) extractMSGAttachments(src, targetDir string, overwrite, dryRun bool, res models.DispatchResult) models.DispatchResult {
	atts, err := parser.ExtractMSGAttachments(src)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if len(atts) == 0 {
		return archiveMSG(src, res, dryRun, "[MSG без вложений -> "+processedMSGDir+"]")
	}
	names := make([]string, 0, len(atts))
	for _, att := range atts {
		names = append(names, att.Name)
	}
	if dryRun {
		res.Status, res.TargetPath = statusDryRun, targetDir
		res.Message = withNote(res.Message, fmt.Sprintf("-> извлечь вложения (%d): %s -> %s",
			len(atts), strings.Join(names, ", "), targetDir))
		return res
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	for _, att := range atts {
		if err := writeAttachment(targetDir, att, overwrite); err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
	}
	archived := archiveMSG(src, res, false, "")
	archived.Message = withNote(archived.Message, fmt.Sprintf("[вложения извлечены (%d) -> %s]",
		len(atts), targetDir))
	return archived
}

// writeAttachment files one payload, skipping an identical copy and numbering
// a differing one so a refreshed export never clobbers the old one silently.
func writeAttachment(dir string, att parser.MSGAttachment, overwrite bool) error {
	path := filepath.Join(dir, att.Name)
	if data, err := os.ReadFile(path); err == nil && !overwrite {
		if bytes.Equal(data, att.Data) {
			return nil
		}
		path = ResolveTargetFilename(att.Name, dir, true)
	}
	return os.WriteFile(path, att.Data, 0o644)
}

// archiveMSG moves a processed mail into <sourceDir>/_PROCESSED_MSG.
func archiveMSG(src string, res models.DispatchResult, dryRun bool, note string) models.DispatchResult {
	dir := filepath.Join(filepath.Dir(src), processedMSGDir)
	res.TargetPath = filepath.Join(dir, filepath.Base(src))
	if note != "" {
		res.Message = withNote(res.Message, note)
	}
	if dryRun {
		res.Status = statusDryRun
		return res
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	dst := ResolveTargetFilename(filepath.Base(src), dir, true)
	if err := moveFile(src, dst); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.TargetPath, res.Status = dst, statusMoved
	return res
}
