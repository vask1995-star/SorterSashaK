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
func (d *Dispatcher) extractMSGAttachments(src, incomingDir, targetDir, destRoot string, overwrite, dryRun bool, res models.DispatchResult) models.DispatchResult {
	atts, err := parser.ExtractMSGAttachments(src)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if len(atts) == 0 {
		return archiveMSG(src, d.Undo, res, dryRun, "[MSG без вложений -> "+processedMSGDir+"]")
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
	if d.Undo != nil {
		d.Undo.SetRoots(d.BaseRoot, incomingDir)
	}
	if _, err := SafeMkdirAll(destRoot, targetDir); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	for _, att := range atts {
		if err := writeAttachment(targetDir, destRoot, incomingDir, att, overwrite, d.Undo); err != nil {
			res.Status, res.Message = statusError, err.Error()
			return res
		}
	}
	archived := archiveMSG(src, d.Undo, res, false, "")
	if archived.Status == statusError {
		return archived
	}
	archived.Message = withNote(archived.Message, fmt.Sprintf("[вложения извлечены (%d) -> %s]",
		len(atts), targetDir))
	return archived
}

// writeAttachment files one payload safely: distinguishing ErrNotExist from I/O
// errors, skipping identical copies, numbering collisions when !overwrite, and
// creating Undo backups when overwrite=true.
func writeAttachment(dir, destRoot, incomingDir string, att parser.MSGAttachment, overwrite bool, undo *UndoRecorder) error {
	if err := ValidateSafeSegment(att.Name); err != nil {
		return err
	}
	path := filepath.Join(dir, att.Name)
	if _, err := ValidatePathWithinRoot(destRoot, path, false); err != nil {
		return err
	}

	_, statErr := os.Lstat(path)
	switch {
	case statErr == nil:
		if err := CheckSourceFileSafe(destRoot, path); err != nil {
			return err
		}
		if !overwrite {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Equal(data, att.Data) {
				return nil
			}
			path = ResolveTargetFilename(att.Name, dir, true)
			if _, err := ValidatePathWithinRoot(destRoot, path, false); err != nil {
				return err
			}
			return stageWriteExclusive(path, att.Data, undo)
		}
		backupPath := ""
		if undo != nil {
			var err error
			if backupPath, err = undo.Backup(path, incomingDir); err != nil {
				return err
			}
		}
		if err := stageOverwriteAttachment(path, att.Data); err != nil {
			return err
		}
		if undo != nil {
			undo.Add(UndoRecord{Dst: path, BackupPath: backupPath, Action: "delete"})
		}
		return nil
	case os.IsNotExist(statErr):
		return stageWriteExclusive(path, att.Data, undo)
	default:
		return statErr
	}
}

func stageWriteExclusive(path string, data []byte, undo *UndoRecorder) error {
	tmpName, err := writeTempBytes(filepath.Dir(path), ".tmp-att-*", data)
	if err != nil {
		return err
	}
	if err := promoteExclusive(tmpName, path, defaultMoveOps); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if undo != nil {
		undo.Add(UndoRecord{Dst: path, Action: "delete"})
	}
	return nil
}

func stageOverwriteAttachment(path string, data []byte) error {
	tmpName, err := writeTempBytes(filepath.Dir(path), ".tmp-att-ov-*", data)
	if err != nil {
		return err
	}
	if err := swapTempIntoTarget(tmpName, path, defaultMoveOps); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func writeTempBytes(dir, pattern string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	_, wErr := tmp.Write(data)
	cErr := tmp.Close()
	if wErr != nil {
		_ = os.Remove(tmpName)
		return "", wErr
	}
	if cErr != nil {
		_ = os.Remove(tmpName)
		return "", cErr
	}
	return tmpName, nil
}

// archiveMSG moves a processed mail into <sourceDir>/_PROCESSED_MSG.
func archiveMSG(src string, undo *UndoRecorder, res models.DispatchResult, dryRun bool, note string) models.DispatchResult {
	parent := filepath.Dir(src)
	dir := filepath.Join(parent, processedMSGDir)
	res.TargetPath = filepath.Join(dir, filepath.Base(src))
	if note != "" {
		res.Message = withNote(res.Message, note)
	}
	if dryRun {
		res.Status = statusDryRun
		return res
	}
	if _, err := SafeMkdirAll(parent, dir); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	dst := ResolveTargetFilename(filepath.Base(src), dir, true)
	if _, err := ValidatePathWithinRoot(parent, dst, false); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if err := moveFile(src, dst); err != nil {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	if undo != nil {
		undo.Add(UndoRecord{Src: src, Dst: dst, Action: "move"})
	}
	res.TargetPath, res.Status = dst, statusMoved
	return res
}
