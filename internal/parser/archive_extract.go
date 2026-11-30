package parser

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

type archiveLimits struct {
	maxFiles      int
	maxFileBytes  int64
	maxTotalBytes int64
}

var defaultArchiveLimits = archiveLimits{
	maxFiles:      2048,
	maxFileBytes:  64 << 20,
	maxTotalBytes: 256 << 20,
}

// cp866High maps OEM CP866 bytes 0x80..0xFF onto Unicode. Russian Windows
// archivers often store names in CP866 without the UTF-8 flag.
const cp866High = "АБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ" +
	"абвгдежзийклмноп" +
	"░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧" +
	"╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀" +
	"рстуфхцчшщъыьэюя" +
	"ЁёЄєЇїЎў°∙·√№¤■\u00a0"

var cp866Table = []rune(cp866High)

// DecodeZipEntryName converts a zip entry name into UTF-8. Entries without the
// UTF-8 flag are decoded from OEM CP866 when they are not valid UTF-8.
func DecodeZipEntryName(f *zip.File) string {
	name := f.Name
	if utf8.ValidString(name) && !f.NonUTF8 {
		return name
	}
	raw := []byte(name)
	out := make([]rune, 0, len(raw))
	for _, b := range raw {
		if b < 0x80 {
			out = append(out, rune(b))
			continue
		}
		out = append(out, cp866Table[b-0x80])
	}
	return string(out)
}

// ListArchiveEntries returns decoded file entry names without extracting.
func ListArchiveEntries(src string) ([]string, error) {
	return listArchiveEntriesWithLimit(src, defaultArchiveLimits.maxFiles)
}

func listArchiveEntriesWithLimit(src string, maxFiles int) ([]string, error) {
	if strings.ToLower(filepath.Ext(src)) != ".zip" {
		return nil, fmt.Errorf("список файлов доступен только для .zip: %s", filepath.Base(src))
	}
	reader, err := zip.OpenReader(src)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	if len(reader.File) > maxFiles {
		return nil, fmt.Errorf("превышен лимит записей в архиве (%d > %d)", len(reader.File), maxFiles)
	}
	names := make([]string, 0, len(reader.File))
	for _, entry := range reader.File {
		if isUnsafeZipMode(entry.Mode()) {
			return nil, fmt.Errorf("запрещена ссылка или спецфайл в архиве: %s", DecodeZipEntryName(entry))
		}
		decoded := DecodeZipEntryName(entry)
		name := strings.TrimSpace(filepath.ToSlash(decoded))
		if name == "" || strings.HasSuffix(name, "/") || strings.HasPrefix(filepath.Base(name), ".") {
			continue
		}
		if _, err := safeArchivePath(".", name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// IsArchive reports whether the file is a multi-file archive Sorter can unpack.
func IsArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".rar":
		return true
	}
	return false
}

// ExtractArchive unpacks every file of a .zip/.rar archive into destDir and
// returns the extracted paths. RAR support relies on WinRAR/UnRAR/7z.
func ExtractArchive(src, destDir string) ([]string, error) {
	return extractArchiveWithLimits(src, destDir, defaultArchiveLimits)
}

func extractArchiveWithLimits(src, destDir string, limits archiveLimits) ([]string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	var err error
	switch strings.ToLower(filepath.Ext(src)) {
	case ".zip":
		err = extractZipWithLimits(src, destDir, limits)
	case ".rar":
		err = extractRARWithLimits(src, destDir, limits)
	default:
		err = fmt.Errorf("неподдерживаемый архив: %s", filepath.Base(src))
	}
	if err != nil {
		return nil, err
	}
	return listExtracted(destDir)
}

func extractZipWithLimits(src, destDir string, limits archiveLimits) error {
	reader, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer reader.Close()

	if len(reader.File) > limits.maxFiles {
		return fmt.Errorf("превышен лимит записей в архиве (%d > %d)", len(reader.File), limits.maxFiles)
	}
	var totalBytes int64
	for _, entry := range reader.File {
		if isUnsafeZipMode(entry.Mode()) {
			return fmt.Errorf("запрещена ссылка или спецфайл в архиве: %s", DecodeZipEntryName(entry))
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.UncompressedSize64 > uint64(limits.maxFileBytes) {
			return fmt.Errorf("файл в архиве превышает лимит размера: %s", DecodeZipEntryName(entry))
		}
		target, err := safeArchivePath(destDir, DecodeZipEntryName(entry))
		if err != nil {
			return err
		}
		if err := ensureNoSymlinkChain(destDir, target); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		written, err := writeZipEntryLimited(entry, target, limits.maxFileBytes, limits.maxTotalBytes-totalBytes)
		if err != nil {
			return err
		}
		totalBytes += written
	}
	return nil
}

func isUnsafeZipMode(mode os.FileMode) bool {
	return mode&(os.ModeSymlink|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeIrregular) != 0
}

func writeZipEntryLimited(entry *zip.File, target string, maxFile, remaining int64) (int64, error) {
	if remaining <= 0 {
		return 0, fmt.Errorf("превышен общий лимит распаковки архива")
	}
	capBytes := maxFile
	if remaining < capBytes {
		capBytes = remaining
	}
	in, err := entry.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	written, copyErr := io.Copy(out, io.LimitReader(in, capBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(target)
		return 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(target)
		return 0, closeErr
	}
	if written > maxFile {
		_ = os.Remove(target)
		return 0, fmt.Errorf("файл в архиве превышает лимит размера (Zip Bomb): %s", entry.Name)
	}
	if written > remaining {
		_ = os.Remove(target)
		return 0, fmt.Errorf("превышен общий лимит распаковки архива (Zip Bomb)")
	}
	return written, nil
}

func listExtracted(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		files = append(files, path)
		return nil
	})
	sort.Strings(files)
	return files, err
}
