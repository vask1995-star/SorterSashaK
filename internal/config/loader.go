package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
)

// DefaultBaseWellsRoot is used when settings.json is missing or empty.
const DefaultBaseWellsRoot = `C:\USERS\B001636\NEXTCLOUD6`

// LoadRules reads rules.json and normalizes pads and extensions.
// A missing file yields an empty config so the first run works.
func LoadRules(path string) (*models.RulesConfig, error) {
	cfg := &models.RulesConfig{}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}

	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}

	cfg.ActivePads = normalizePads(cfg.ActivePads)
	for i := range cfg.CategoryRules {
		cfg.CategoryRules[i].Extensions = normalizeExtensions(cfg.CategoryRules[i].Extensions)
	}
	if err := ValidateRules(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// SaveActivePads rewrites active_pads, keeping existing category rules intact.
func SaveActivePads(path string, pads []string) error {
	cfg, err := LoadRules(path)
	if err != nil {
		return err
	}
	cfg.ActivePads = normalizePads(pads)
	if err := ValidateRules(cfg); err != nil {
		return err
	}
	return writeJSON(path, cfg)
}

// SaveRules rewrites rules.json while keeping normalized pads and extensions.
func SaveRules(path string, cfg *models.RulesConfig) error {
	if cfg == nil {
		return fmt.Errorf("config: rules is nil")
	}
	cfg.ActivePads = normalizePads(cfg.ActivePads)
	for i := range cfg.CategoryRules {
		cfg.CategoryRules[i].Extensions = normalizeExtensions(cfg.CategoryRules[i].Extensions)
	}
	if err := ValidateRules(cfg); err != nil {
		return err
	}
	return writeJSON(path, cfg)
}

// LoadAppSettings reads settings.json, falling back to defaults.
func LoadAppSettings(path string) (*models.AppSettings, error) {
	settings := &models.AppSettings{BaseWellsRoot: DefaultBaseWellsRoot}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return settings, nil
		}
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}

	if err := json.Unmarshal(data, settings); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if settings.BaseWellsRoot == "" {
		settings.BaseWellsRoot = DefaultBaseWellsRoot
	}
	if err := ValidateAppSettings(settings); err != nil {
		return nil, err
	}
	return settings, nil
}

// SaveAppSettings writes settings.json as formatted JSON.
func SaveAppSettings(path string, settings *models.AppSettings) error {
	if settings == nil {
		return fmt.Errorf("config: settings is nil")
	}
	if settings.BaseWellsRoot == "" {
		settings.BaseWellsRoot = DefaultBaseWellsRoot
	}
	if err := ValidateAppSettings(settings); err != nil {
		return err
	}
	return writeJSON(path, settings)
}

func normalizePads(pads []string) []string {
	out := make([]string, 0, len(pads))
	for _, pad := range pads {
		pad = strings.ToUpper(strings.TrimSpace(pad))
		if pad != "" {
			out = append(out, pad)
		}
	}
	return out
}

func normalizeExtensions(exts []string) []string {
	out := make([]string, 0, len(exts))
	for _, ext := range exts {
		ext = strings.ToLower(strings.TrimSpace(ext))
		ext = strings.TrimLeft(ext, ".")
		if ext != "" {
			out = append(out, ext)
		}
	}
	return out
}

func writeJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("config: create %s: %w", dir, err)
	}

	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", path, err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("config: temp %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: close %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: rename %s: %w", path, err)
	}
	tmpName = ""
	return nil
}
