package config

import (
	"fmt"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
)

var windowsReservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// ValidateRules checks active_pads and category rule folder patterns for path safety.
func ValidateRules(cfg *models.RulesConfig) error {
	if cfg == nil {
		return fmt.Errorf("config: rules is nil")
	}
	for _, pad := range cfg.ActivePads {
		if err := validateSafeSegment(pad); err != nil {
			return fmt.Errorf("config: invalid active_pad %q: %w", pad, err)
		}
	}
	for _, rule := range cfg.CategoryRules {
		if err := validateRulePaths(rule); err != nil {
			return err
		}
	}
	return nil
}

// ValidateAppSettings checks persisted root paths against traversal, UNC and ADS.
func ValidateAppSettings(settings *models.AppSettings) error {
	if settings == nil {
		return fmt.Errorf("config: settings is nil")
	}
	if err := validateRootSetting("base_wells_root", settings.BaseWellsRoot); err != nil {
		return err
	}
	if err := validateRootSetting("last_incoming_dir", settings.LastIncomingDir); err != nil {
		return err
	}
	return nil
}

func validateRulePaths(rule models.CategoryRule) error {
	sub := strings.TrimSpace(rule.TargetSubfolder)
	if sub != "" && sub != "_UNCLASSIFIED" {
		if err := validateSubfolderPattern(sub); err != nil {
			return fmt.Errorf("config: rule %q target_subfolder %q: %w", rule.Name, rule.TargetSubfolder, err)
		}
	}
	if appendSub := strings.TrimSpace(rule.AppendRunSubfolder); appendSub != "" {
		if err := validateSubfolderPattern(appendSub); err != nil {
			return fmt.Errorf("config: rule %q append_run_subfolder %q: %w", rule.Name, rule.AppendRunSubfolder, err)
		}
	}
	return nil
}

func validateSubfolderPattern(pattern string) error {
	if hasControlChars(pattern) {
		return fmt.Errorf("control characters are not allowed")
	}
	if strings.HasPrefix(pattern, "/") || strings.HasPrefix(pattern, `\`) ||
		strings.Contains(pattern, `\`) || filepath.IsAbs(pattern) || filepath.VolumeName(pattern) != "" {
		return fmt.Errorf("must be a relative forward-slash subpath")
	}
	if strings.Contains(pattern, ":") {
		return fmt.Errorf("colon is not allowed")
	}
	resolved := strings.ReplaceAll(pattern, "{run}", "100")
	for _, seg := range strings.Split(resolved, "/") {
		if err := validateSafeSegment(seg); err != nil {
			return err
		}
	}
	return nil
}

func validateSafeSegment(seg string) error {
	if seg == "" || seg == "." || seg == ".." {
		return fmt.Errorf("unsafe path segment %q", seg)
	}
	if strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, ".") {
		return fmt.Errorf("trailing space or dot in %q", seg)
	}
	if hasControlChars(seg) || strings.ContainsAny(seg, `<>:"/\|?*`) {
		return fmt.Errorf("invalid characters in %q", seg)
	}
	stem := strings.TrimRight(seg, " .")
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(stem)]; reserved {
		return fmt.Errorf("reserved Windows name %q", seg)
	}
	return nil
}

func validateRootSetting(field, raw string) error {
	if raw == "" {
		return nil
	}
	if hasControlChars(raw) {
		return fmt.Errorf("config: %s contains control characters", field)
	}
	if strings.HasPrefix(raw, `\\`) || strings.HasPrefix(raw, "//") {
		return fmt.Errorf("config: %s cannot be a UNC or device path", field)
	}
	vol := filepath.VolumeName(raw)
	rest := raw[len(vol):]
	if strings.Contains(rest, ":") {
		return fmt.Errorf("config: %s contains unexpected colon", field)
	}
	if strings.ContainsAny(rest, `<>"|?*`) {
		return fmt.Errorf("config: %s contains invalid path characters", field)
	}
	for _, seg := range strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return fmt.Errorf("config: %s cannot contain parent traversal", field)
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
