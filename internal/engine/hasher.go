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

var (
	leadingNumberPattern = regexp.MustCompile(`^(\d+)[._\s-]`)
	numberPrefixPattern  = regexp.MustCompile(`^\d+[._\s-]+`)
)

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
		match := leadingNumberPattern.FindStringSubmatch(entry.Name())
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

// ResolveTargetFilename builds the destination path for srcFilename.
// When autoNumber is set the file is prefixed with the next sequence number;
// otherwise the name is kept and a _copyN suffix is added on collision.
func ResolveTargetFilename(srcFilename, destDir string, autoNumber bool) string {
	if autoNumber {
		cleanName := numberPrefixPattern.ReplaceAllString(srcFilename, "")
		return filepath.Join(destDir, fmt.Sprintf("%d_%s", NextSequenceNumber(destDir), cleanName))
	}

	target := filepath.Join(destDir, srcFilename)
	if !pathExists(target) {
		return target
	}
	ext := filepath.Ext(srcFilename)
	base := strings.TrimSuffix(srcFilename, ext)
	for i := 1; ; i++ {
		candidate := filepath.Join(destDir, fmt.Sprintf("%s_copy%d%s", base, i, ext))
		if !pathExists(candidate) {
			return candidate
		}
	}
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
