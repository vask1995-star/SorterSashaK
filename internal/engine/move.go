package engine

import (
	"io"
	"os"
	"path/filepath"

	"drilling-dispatcher/internal/models"
)

// moveFile renames src to dst, falling back to copy+remove across volumes.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}

// overwriteFile replaces dst with src, removing the old file first on Windows
// where rename cannot clobber an existing target.
func overwriteFile(src, dst string) error {
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	return moveFile(src, dst)
}

// MoveFile moves src to dst, creating the parent folder when needed.
func MoveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	return moveFile(src, dst)
}

// moveToDuplicates parks a duplicate source file in <incomingDir>/_DUPLICATES,
// replacing any same-named file already parked there.
func moveToDuplicates(srcPath, incomingDir string) (string, error) {
	dupDir := filepath.Join(incomingDir, "_DUPLICATES")
	if err := os.MkdirAll(dupDir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(dupDir, filepath.Base(srcPath))
	if err := os.Remove(destPath); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := moveFile(srcPath, destPath); err != nil {
		return "", err
	}
	return destPath, nil
}

// handleDuplicate records or performs duplicate parking for ProcessFile.
func handleDuplicate(srcPath, incomingDir, existing, note string, dryRun bool, res *models.DispatchResult) {
	if dryRun {
		res.Status, res.Message = statusDryRun, withNote(note, "[ПРОПУЩЕН: ДУБЛИКАТ] "+existing)
		return
	}
	destPath, err := moveToDuplicates(srcPath, incomingDir)
	if err != nil {
		res.Status, res.Message = statusError, err.Error()
		return
	}
	res.Status = statusSkipped
	res.Message = withNote(note, "[ДУБЛИКАТ -> _DUPLICATES] "+filepath.Base(destPath))
}
