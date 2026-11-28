package parser

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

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
	if strings.ToLower(filepath.Ext(src)) != ".zip" {
		return nil, fmt.Errorf("список файлов доступен только для .zip: %s", filepath.Base(src))
	}
	reader, err := zip.OpenReader(src)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	names := make([]string, 0, len(reader.File))
	for _, entry := range reader.File {
		name := strings.TrimSpace(filepath.ToSlash(DecodeZipEntryName(entry)))
		if name == "" || strings.HasSuffix(name, "/") || strings.HasPrefix(filepath.Base(name), ".") {
			continue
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
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	var err error
	switch strings.ToLower(filepath.Ext(src)) {
	case ".zip":
		err = extractZip(src, destDir)
	case ".rar":
		err = extractRAR(src, destDir)
	default:
		err = fmt.Errorf("неподдерживаемый архив: %s", filepath.Base(src))
	}
	if err != nil {
		return nil, err
	}
	return listExtracted(destDir)
}

func extractZip(src, destDir string) error {
	reader, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer reader.Close()

	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		target, err := safeArchivePath(destDir, DecodeZipEntryName(entry))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := writeZipEntry(entry, target); err != nil {
			return err
		}
	}
	return nil
}

func writeZipEntry(entry *zip.File, target string) error {
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type rarTool struct {
	path  string
	seven bool
}

func extractRAR(src, destDir string) error {
	tool, err := findRARTool()
	if err != nil {
		return err
	}
	dest := destDir + string(os.PathSeparator)
	var args []string
	if tool.seven {
		args = []string{"x", "-y", "-o" + destDir, src}
	} else {
		args = []string{"x", "-y", "-o+", src, dest}
	}
	cmd := exec.Command(tool.path, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v (%s)", filepath.Base(tool.path), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func findRARTool() (rarTool, error) {
	for _, name := range []string{"WinRAR.exe", "UnRAR.exe", "7z.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return rarTool{path: path, seven: strings.EqualFold(name, "7z.exe")}, nil
		}
	}
	roots := []string{`C:\Program Files\WinRAR`, `C:\Program Files (x86)\WinRAR`}
	for _, root := range roots {
		for _, name := range []string{"WinRAR.exe", "UnRAR.exe", "7z.exe"} {
			path := filepath.Join(root, name)
			if _, err := os.Stat(path); err == nil {
				return rarTool{path: path, seven: strings.EqualFold(name, "7z.exe")}, nil
			}
		}
	}
	if path, err := exec.LookPath("7z"); err == nil {
		return rarTool{path: path, seven: true}, nil
	}
	return rarTool{}, errors.New("не найден WinRAR.exe / UnRAR.exe / 7z.exe для распаковки .rar")
}

func safeArchivePath(destDir, name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("небезопасный путь в архиве: %s", name)
	}
	target := filepath.Join(destDir, clean)
	rel, err := filepath.Rel(destDir, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("небезопасный путь в архиве: %s", name)
	}
	return target, nil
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
