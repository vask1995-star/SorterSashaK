package engine

import (
	"fmt"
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

// ValidateSafeSegment rejects empty, traversal, ADS, invalid or Windows-reserved path segments.
func ValidateSafeSegment(seg string) error {
	if seg == "" || seg == "." || seg == ".." {
		return fmt.Errorf("небезопасный сегмент пути: %q", seg)
	}
	if strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, ".") {
		return fmt.Errorf("недопустимый завершающий символ в сегменте пути: %q", seg)
	}
	if hasControlChars(seg) || strings.ContainsAny(seg, `<>:"/\|?*`) {
		return fmt.Errorf("недопустимые символы в пути: %q", seg)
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

// ValidateRelativeSubpath checks that sub is a clean forward-slash relative path.
func ValidateRelativeSubpath(sub string) error {
	if sub == "" {
		return fmt.Errorf("пустой относительный путь")
	}
	if hasControlChars(sub) || strings.HasPrefix(sub, "/") || strings.HasPrefix(sub, `\`) ||
		strings.Contains(sub, `\`) || filepath.IsAbs(sub) || filepath.VolumeName(sub) != "" {
		return fmt.Errorf("недопустимый относительный путь: %q", sub)
	}
	if strings.Contains(sub, ":") {
		return fmt.Errorf("недопустимый символ ':' в пути: %q", sub)
	}
	for _, seg := range strings.Split(sub, "/") {
		if err := ValidateSafeSegment(seg); err != nil {
			return err
		}
	}
	return nil
}

// ValidatePathWithinRoot ensures target stays lexically inside root and has no
// symlinks or Windows junctions along any existing path component from root.
func ValidatePathWithinRoot(root, target string, allowRoot bool) (string, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("пустой корневой или целевой путь")
	}
	if hasControlChars(root) || hasControlChars(target) {
		return "", fmt.Errorf("управляющие символы в пути")
	}
	if isUNCOrDevicePath(root) || isUNCOrDevicePath(target) {
		return "", fmt.Errorf("UNC или device-путь запрещён")
	}
	if err := validateRawTailSegments(target); err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.VolumeName(absRoot), filepath.VolumeName(absTarget)) {
		return "", fmt.Errorf("путь %q выходит за пределы тома корня %q", target, root)
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("путь %q выходит за пределы корня %q", target, root)
	}
	if rel == "." {
		if !allowRoot {
			return "", fmt.Errorf("путь %q совпадает с корнем %q", target, root)
		}
		if err := checkExistingDirNotReparse(absRoot); err != nil {
			return "", err
		}
		return absTarget, nil
	}
	segments := strings.Split(rel, string(filepath.Separator))
	for _, seg := range segments {
		if err := ValidateSafeSegment(seg); err != nil {
			return "", err
		}
	}
	if err := checkChainNoReparse(absRoot, segments); err != nil {
		return "", err
	}
	return absTarget, nil
}

// validateRawTailSegments catches Windows trailing spaces/dots before filepath.Abs
// calls GetFullPathNameW, which strips them silently.
func validateRawTailSegments(target string) error {
	vol := filepath.VolumeName(target)
	rest := target[len(vol):]
	for _, seg := range strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == "." || seg == ".." {
			continue
		}
		if strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, ".") {
			return fmt.Errorf("недопустимый завершающий символ в сегменте пути: %q", seg)
		}
	}
	return nil
}

func isUNCOrDevicePath(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 {
			return true
		}
	}
	return false
}
