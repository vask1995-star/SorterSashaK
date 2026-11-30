package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SafeMkdirAll validates targetDir inside root and creates missing directories
// component-by-component, rejecting any symlink or junction on disk.
func SafeMkdirAll(root, targetDir string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absTarget, err := ValidatePathWithinRoot(absRoot, targetDir, true)
	if err != nil {
		return "", err
	}
	if err := ensureRealDir(absRoot, true); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return absTarget, nil
	}
	cur := absRoot
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		if err := ensureRealDir(cur, false); err != nil {
			return "", err
		}
	}
	return ValidatePathWithinRoot(absRoot, absTarget, true)
}

// CheckSourceFileSafe verifies filePath is a regular non-reparse file (and inside root when non-empty).
func CheckSourceFileSafe(root, filePath string) error {
	if root != "" {
		if _, err := ValidatePathWithinRoot(root, filePath, false); err != nil {
			return err
		}
	} else if isUNCOrDevicePath(filePath) || hasControlChars(filePath) {
		return fmt.Errorf("небезопасный путь источника: %q", filePath)
	}
	info, err := os.Lstat(filePath)
	if err != nil {
		return err
	}
	reparse, err := isReparseOrSymlink(filePath, info)
	if err != nil {
		return err
	}
	if reparse || !info.Mode().IsRegular() {
		return fmt.Errorf("источник не является обычным файлом (symlink/junction/каталог): %s", filePath)
	}
	return nil
}

func checkChainNoReparse(absRoot string, segments []string) error {
	info, err := os.Lstat(absRoot)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := verifyDirEntrySafe(absRoot, info); err != nil {
		return err
	}
	cur := absRoot
	for i, seg := range segments {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		reparse, err := isReparseOrSymlink(cur, info)
		if err != nil {
			return err
		}
		if reparse {
			return fmt.Errorf("обнаружена символическая ссылка или junction: %s", cur)
		}
		if i < len(segments)-1 && !info.IsDir() {
			return fmt.Errorf("промежуточный компонент не является каталогом: %s", cur)
		}
	}
	return nil
}

func checkExistingDirNotReparse(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return verifyDirEntrySafe(path, info)
}

func ensureRealDir(path string, allowRoot bool) error {
	info, err := os.Lstat(path)
	if err == nil {
		return verifyDirEntrySafe(path, info)
	}
	if !os.IsNotExist(err) {
		return err
	}
	if allowRoot {
		if mkErr := os.MkdirAll(path, 0o755); mkErr != nil {
			return mkErr
		}
	} else if mkErr := os.Mkdir(path, 0o755); mkErr != nil && !os.IsExist(mkErr) {
		return mkErr
	}
	info, err = os.Lstat(path)
	if err != nil {
		return err
	}
	return verifyDirEntrySafe(path, info)
}

func verifyDirEntrySafe(path string, info os.FileInfo) error {
	reparse, err := isReparseOrSymlink(path, info)
	if err != nil {
		return err
	}
	if reparse {
		return fmt.Errorf("обнаружена символическая ссылка или junction: %s", path)
	}
	if !info.IsDir() {
		return fmt.Errorf("ожидался каталог: %s", path)
	}
	return nil
}
