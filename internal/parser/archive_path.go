package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

func validateSafeFileSegment(seg string) error {
	if seg == "" || seg == "." || seg == ".." {
		return fmt.Errorf("небезопасное имя файла: %q", seg)
	}
	if strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, ".") {
		return fmt.Errorf("недопустимый завершающий символ в имени: %q", seg)
	}
	if hasControlChars(seg) || strings.ContainsAny(seg, `<>:"/\|?*`) {
		return fmt.Errorf("недопустимые символы в имени файла: %q", seg)
	}
	stem := strings.TrimRight(seg, " .")
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(stem)]; reserved {
		return fmt.Errorf("зарезервированное имя Windows: %q", seg)
	}
	return nil
}

func safeArchivePath(destDir, name string) (string, error) {
	if strings.TrimSpace(name) == "" || hasControlChars(name) {
		return "", fmt.Errorf("небезопасный путь в архиве: %q", name)
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) ||
		strings.Contains(name, `\`) || strings.Contains(name, ":") ||
		filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return "", fmt.Errorf("небезопасный путь в архиве: %s", name)
	}
	trimmed := strings.TrimSuffix(name, "/")
	for _, seg := range strings.Split(trimmed, "/") {
		if err := validateSafeFileSegment(seg); err != nil {
			return "", fmt.Errorf("небезопасный путь в архиве %q: %w", name, err)
		}
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absDest, filepath.FromSlash(trimmed))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absDest, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("выход за каталог распаковки: %s", name)
	}
	return absTarget, nil
}

func ensureNoSymlinkChain(root, target string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRoot, target)
	if err != nil {
		return err
	}
	cur := absRoot
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return fmt.Errorf("обнаружена ссылка при распаковке: %s", cur)
		}
	}
	return nil
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 {
			return true
		}
	}
	return false
}
