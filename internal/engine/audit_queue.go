package engine

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/parser"
)

const (
	maxAuditZipBytes   int64 = 64 << 20
	maxAuditZipEntries       = 2048
)

// queueWellPattern finds pad-well tokens inside queued file names.
var queueWellPattern = regexp.MustCompile(`\d{1,3}-\d{1,3}\p{L}?`)

// CollectIncomingFiles lists candidate queued documents in the Sorter folder.
func CollectIncomingFiles(root string) []string {
	return CollectIncomingFilesContext(context.Background(), root)
}

// CollectIncomingFilesContext lists queued documents while honoring ctx cancellation
// and enforcing zip metadata limits.
func CollectIncomingFilesContext(ctx context.Context, root string) []string {
	if strings.TrimSpace(root) == "" || ctx.Err() != nil {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			name := strings.ToUpper(entry.Name())
			if strings.HasPrefix(name, "_PROCESSED") || name == "_DUPLICATES" || name == "_UNRESOLVED" || name == "_UNDO_BACKUP" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".zip") {
			for _, inner := range zipEntryNames(ctx, path) {
				files = append(files, entry.Name()+"/"+inner)
			}
		}
		files = append(files, entry.Name())
		return nil
	})
	return files
}

// zipEntryNames reads only the zip central directory within strict size/count bounds.
func zipEntryNames(ctx context.Context, path string) []string {
	if ctx.Err() != nil {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || info.Size() > maxAuditZipBytes || !info.Mode().IsRegular() {
		return nil
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer reader.Close()

	if len(reader.File) > maxAuditZipEntries {
		return nil
	}
	names := make([]string, 0, len(reader.File))
	for _, entry := range reader.File {
		if ctx.Err() != nil {
			return names
		}
		name := strings.TrimSpace(filepath.ToSlash(parser.DecodeZipEntryName(entry)))
		if name == "" || strings.HasSuffix(name, "/") || strings.HasPrefix(filepath.Base(name), ".") {
			continue
		}
		names = append(names, name)
	}
	return names
}

// filterQueueForWell keeps archive entries only when the archive itself belongs
// to the audited well; loose queued files stay untouched.
func filterQueueForWell(queue []string, well string) []string {
	if well == "" {
		return queue
	}
	kept := make([]string, 0, len(queue))
	for _, name := range queue {
		idx := strings.Index(strings.ToLower(name), ".zip/")
		if idx < 0 || archiveMatchesWell(name[:idx+4], well) {
			kept = append(kept, name)
		}
	}
	return kept
}

func archiveMatchesWell(archive, well string) bool {
	tokens := queueWellPattern.FindAllString(archive, -1)
	if len(tokens) == 0 {
		return true
	}
	for _, token := range tokens {
		if sameWell(token, well) {
			return true
		}
	}
	return false
}
