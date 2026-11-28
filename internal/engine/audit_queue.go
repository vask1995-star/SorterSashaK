package engine

import (
	"archive/zip"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/parser"
)

// queueWellPattern finds pad-well tokens inside queued file names.
var queueWellPattern = regexp.MustCompile(`\d{1,3}-\d{1,3}\p{L}?`)

// CollectIncomingFiles lists candidate queued documents in the Sorter folder.
// Zip archives are opened metadata-only (central directory, no extraction) so
// a field report can be audited before unpacking. Entries are prefixed with the
// archive name to inherit its well/run when the inner name carries none.
func CollectIncomingFiles(root string) []string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			name := strings.ToUpper(entry.Name())
			if strings.HasPrefix(name, "_PROCESSED") || name == "_DUPLICATES" || name == "_UNRESOLVED" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".zip") {
			for _, inner := range zipEntryNames(path) {
				files = append(files, entry.Name()+"/"+inner)
			}
		}
		files = append(files, entry.Name())
		return nil
	})
	return files
}

// zipEntryNames reads only the zip central directory and returns file entries.
func zipEntryNames(path string) []string {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer reader.Close()

	names := make([]string, 0, len(reader.File))
	for _, entry := range reader.File {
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
