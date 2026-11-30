package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
)

type fsMoveOps struct {
	lstat      func(string) (os.FileInfo, error)
	link       func(string, string) error
	rename     func(string, string) error
	open       func(string) (*os.File, error)
	createTemp func(string, string) (*os.File, error)
	copyFn     func(io.Writer, io.Reader) (int64, error)
	remove     func(string) error
}

var defaultMoveOps = fsMoveOps{
	lstat:      os.Lstat,
	link:       os.Link,
	rename:     os.Rename,
	open:       os.Open,
	createTemp: os.CreateTemp,
	copyFn:     io.Copy,
	remove:     os.Remove,
}

// moveFile moves src to dst without overwriting an existing destination.
func moveFile(src, dst string) error {
	return moveFileWithOps(src, dst, defaultMoveOps)
}

func moveFileWithOps(src, dst string, ops fsMoveOps) error {
	if sameFilePath(src, dst) {
		return nil
	}
	if _, err := ops.lstat(dst); err == nil {
		return fmt.Errorf("move: destination exists %s: %w", dst, os.ErrExist)
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := ops.link(src, dst); err == nil {
		if rmErr := ops.remove(src); rmErr != nil {
			_ = ops.remove(dst)
			return rmErr
		}
		return nil
	} else if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("move: destination exists %s: %w", dst, os.ErrExist)
	}

	tmpName, err := copyToTemp(src, filepath.Dir(dst), ".tmp-move-*", ops)
	if err != nil {
		return err
	}
	if err := promoteExclusive(tmpName, dst, ops); err != nil {
		_ = ops.remove(tmpName)
		return err
	}
	if err := ops.remove(src); err != nil {
		_ = ops.remove(dst)
		return err
	}
	return nil
}

func promoteExclusive(tmpName, dst string, ops fsMoveOps) error {
	if err := ops.link(tmpName, dst); err == nil {
		_ = ops.remove(tmpName)
		return nil
	} else if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("move: destination exists %s: %w", dst, os.ErrExist)
	}
	if _, err := ops.lstat(dst); err == nil {
		return fmt.Errorf("move: destination exists %s: %w", dst, os.ErrExist)
	} else if !os.IsNotExist(err) {
		return err
	}
	return ops.rename(tmpName, dst)
}

// overwriteFile stages src into a temporary file next to dst before replacing dst.
func overwriteFile(src, dst string) error {
	return overwriteFileWithOps(src, dst, defaultMoveOps)
}

func overwriteFileWithOps(src, dst string, ops fsMoveOps) error {
	if sameFilePath(src, dst) {
		return nil
	}
	tmpName, err := copyToTemp(src, filepath.Dir(dst), ".tmp-overwrite-*", ops)
	if err != nil {
		return err
	}
	if err := swapTempIntoTarget(tmpName, dst, ops); err != nil {
		_ = ops.remove(tmpName)
		return err
	}
	return ops.remove(src)
}

func swapTempIntoTarget(tmpName, dst string, ops fsMoveOps) error {
	_, statErr := ops.lstat(dst)
	if os.IsNotExist(statErr) {
		if err := ops.link(tmpName, dst); err == nil {
			_ = ops.remove(tmpName)
			return nil
		} else if !errors.Is(err, os.ErrExist) {
			if err := ops.rename(tmpName, dst); err == nil {
				return nil
			}
			// Re-check in case dst appeared concurrently without link support.
			if _, reStatErr := ops.lstat(dst); reStatErr != nil {
				return err
			}
		}
	} else if statErr != nil {
		return statErr
	}

	bakName := tmpName + ".bak"
	if err := ops.rename(dst, bakName); err != nil {
		return err
	}
	if err := ops.rename(tmpName, dst); err != nil {
		if restoreErr := ops.rename(bakName, dst); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore backup %s: %w", bakName, restoreErr))
		}
		return err
	}
	_ = ops.remove(bakName)
	return nil
}

func copyToTemp(src, dir, pattern string, ops fsMoveOps) (string, error) {
	in, err := ops.open(src)
	if err != nil {
		return "", err
	}
	tmp, err := ops.createTemp(dir, pattern)
	if err != nil {
		_ = in.Close()
		return "", err
	}
	tmpName := tmp.Name()

	_, copyErr := ops.copyFn(tmp, in)
	closeInErr := in.Close()
	closeTmpErr := tmp.Close()
	if copyErr != nil {
		_ = ops.remove(tmpName)
		return "", copyErr
	}
	if closeInErr != nil {
		_ = ops.remove(tmpName)
		return "", closeInErr
	}
	if closeTmpErr != nil {
		_ = ops.remove(tmpName)
		return "", closeTmpErr
	}
	return tmpName, nil
}

// MoveFile moves src to dst without overwriting an existing target, creating the parent folder when needed.
func MoveFile(src, dst string) error {
	if err := ValidateSafeSegment(filepath.Base(dst)); err != nil {
		return err
	}
	if err := CheckSourceFileSafe("", src); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return moveFile(src, dst)
}

// OverwriteFile replaces dst with src via temporary staging, creating the parent folder when needed.
func OverwriteFile(src, dst string) error {
	if err := ValidateSafeSegment(filepath.Base(dst)); err != nil {
		return err
	}
	if err := CheckSourceFileSafe("", src); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return overwriteFile(src, dst)
}

// moveToDuplicates parks a duplicate source file in <incomingDir>/_DUPLICATES
// without overwriting existing parked copies that have different contents.
func moveToDuplicates(srcPath, incomingDir string) (string, error) {
	dupDir := filepath.Join(incomingDir, "_DUPLICATES")
	if _, err := SafeMkdirAll(incomingDir, dupDir); err != nil {
		return "", err
	}
	base := filepath.Base(srcPath)
	destPath := filepath.Join(dupDir, base)
	if _, err := os.Lstat(destPath); err == nil {
		destPath = ResolveTargetFilename(base, dupDir, false)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if _, err := ValidatePathWithinRoot(incomingDir, destPath, false); err != nil {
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

func sameFilePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
