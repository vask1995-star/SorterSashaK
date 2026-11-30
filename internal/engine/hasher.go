// Package engine plans file dispatch: hashing, duplicate detection and naming.
// Author: Кокорин Александр
package engine

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const hashChunkSize = 64 * 1024

// leadingSeqPattern matches an already-present sequence prefix such as
// "1_", "1 ", "1-" or "1__" at the start of a filename.
var leadingSeqPattern = regexp.MustCompile(`^(\d+)[_\s-]+`)

// ComputeMD5 streams filePath through a 64KB buffer and returns its lowercase
// hex MD5 digest.
func ComputeMD5(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	digest := md5.New()
	if _, err := io.CopyBuffer(digest, file, make([]byte, hashChunkSize)); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// FindDuplicateInDir reports whether destDir already holds a file with the same
// content as srcPath. Sizes are compared before hashing to skip cheap misses.
func FindDuplicateInDir(srcPath, destDir string) (bool, string, error) {
	if !isDirectory(destDir) {
		return false, "", nil
	}

	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return false, "", err
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return false, "", err
	}

	srcHash := ""
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() != srcInfo.Size() {
			continue
		}
		if srcHash == "" {
			if srcHash, err = ComputeMD5(srcPath); err != nil {
				return false, "", err
			}
		}
		hash, err := ComputeMD5(filepath.Join(destDir, entry.Name()))
		if err != nil {
			continue
		}
		if hash == srcHash {
			return true, entry.Name(), nil
		}
	}
	return false, "", nil
}

// NextSequenceNumber returns the next free numeric prefix for destDir.
func NextSequenceNumber(destDir string) int {
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return 1
	}

	maxIdx, totalFiles := 0, 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		totalFiles++
		match := leadingSeqPattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		if n, err := strconv.Atoi(match[1]); err == nil && n > maxIdx {
			maxIdx = n
		}
	}
	if maxIdx > 0 {
		return maxIdx + 1
	}
	return totalFiles + 1
}

// FindExistingTargetName reports the base name when destDir already holds a
// file under exactly that name.
func FindExistingTargetName(srcFilename, destDir string, autoNumber bool) (string, bool) {
	name, ok, err := findExistingTargetNameChecked(srcFilename, destDir, autoNumber)
	if err != nil {
		return "", false
	}
	return name, ok
}

func findExistingTargetNameChecked(srcFilename, destDir string, autoNumber bool) (string, bool, error) {
	name := filepath.Base(srcFilename)
	if autoNumber && !leadingSeqPattern.MatchString(name) {
		return "", false, nil
	}
	exists, err := checkPathExists(filepath.Join(destDir, name))
	if err != nil {
		return "", false, err
	}
	if exists {
		return name, true, nil
	}
	return "", false, nil
}

// ResolveTargetFilename builds the destination path for srcFilename.
func ResolveTargetFilename(srcFilename, destDir string, autoNumber bool) string {
	target, err := resolveTargetFilenameChecked(srcFilename, destDir, autoNumber)
	if err != nil {
		return filepath.Join(destDir, filepath.Base(srcFilename))
	}
	return target
}

func resolveTargetFilenameChecked(srcFilename, destDir string, autoNumber bool) (string, error) {
	baseName := filepath.Base(srcFilename)
	name := baseName
	if autoNumber && !leadingSeqPattern.MatchString(baseName) {
		name = fmt.Sprintf("%d_%s", NextSequenceNumber(destDir), baseName)
	}

	target := filepath.Join(destDir, name)
	exists, err := checkPathExists(target)
	if err != nil {
		return "", err
	}
	if !exists {
		return target, nil
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i <= 10000; i++ {
		candidate := filepath.Join(destDir, fmt.Sprintf("%s_copy%d%s", base, i, ext))
		exists, err := checkPathExists(candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("слишком много копий с именем %s", name)
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func checkPathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func pathExists(path string) bool {
	exists, err := checkPathExists(path)
	return err == nil && exists
}
