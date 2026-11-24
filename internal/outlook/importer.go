// Package outlook imports rule-matching emails from a running Outlook profile.
// Author: Кокорин Александр
package outlook

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"drilling-dispatcher/internal/engine"
	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

const (
	defaultFolder = "Входящие"
	maxNameRunes  = 120
)

var invalidNameChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

// ShouldImportEmail reports whether an email matches a rules.json category.
// Emails with a pad/well but no rule stay in Outlook (general chatter).
func ShouldImportEmail(subject string, attachments []string, rules *models.RulesConfig) (bool, string, string, string) {
	if rules == nil {
		rules = &models.RulesConfig{}
	}

	pad, well := findPadAndWell(subject, attachments, rules.ActivePads)
	if pad == "" && well == "" {
		return false, "", "", ""
	}
	if category := matchCategory(subject, attachments, rules.CategoryRules); category != "" {
		return true, pad, well, category
	}
	return false, pad, well, ""
}

func findPadAndWell(subject string, attachments []string, activePads []string) (string, string) {
	if pad, well := parser.ExtractPadAndWell(subject, activePads); pad != "" || well != "" {
		return pad, well
	}
	for _, attachment := range attachments {
		if pad, well := parser.ExtractPadAndWell(attachment, activePads); pad != "" || well != "" {
			return pad, well
		}
	}
	return "", ""
}

func matchCategory(subject string, attachments []string, categoryRules []models.CategoryRule) string {
	if category, _, _ := engine.ClassifyFile(subject+".msg", categoryRules); category != "_UNCLASSIFIED" {
		return category
	}
	for _, attachment := range attachments {
		if category, _, _ := engine.ClassifyFile(attachment, categoryRules); category != "_UNCLASSIFIED" {
			return category
		}
	}
	return ""
}

// msgFileName builds a safe .msg name from the subject.
func msgFileName(subject string, fallback int) string {
	name := invalidNameChars.ReplaceAllString(subject, "_")
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, " .")
	if name == "" {
		name = fmt.Sprintf("email_%d", fallback)
	}
	if runes := []rune(name); len(runes) > maxNameRunes {
		name = strings.TrimSpace(string(runes[:maxNameRunes]))
	}
	return name + ".msg"
}

// uniqueName avoids clashing with files on disk and within the same batch.
func uniqueName(dir, name string, used map[string]bool) string {
	stem := strings.TrimSuffix(name, ".msg")
	candidate := name
	for counter := 1; ; counter++ {
		if _, err := os.Stat(filepath.Join(dir, candidate)); err != nil && !used[candidate] {
			used[candidate] = true
			return candidate
		}
		candidate = fmt.Sprintf("%s_%d.msg", stem, counter)
	}
}

func joinIDs(pad, well string) string {
	if well != "" {
		return well
	}
	return pad
}

func encodeCommand(script string) string {
	units := utf16.Encode([]rune(script))
	buffer := make([]byte, len(units)*2)
	for i, unit := range units {
		buffer[i*2] = byte(unit)
		buffer[i*2+1] = byte(unit >> 8)
	}
	return base64.StdEncoding.EncodeToString(buffer)
}

// writeTempConfig stores PowerShell parameters as UTF-8 JSON.
func writeTempConfig(payload any) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("outlook: кодирование параметров: %w", err)
	}
	file, err := os.CreateTemp("", "outlook-*.json")
	if err != nil {
		return "", fmt.Errorf("outlook: временный файл: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return "", fmt.Errorf("outlook: запись параметров: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("outlook: закрытие параметров: %w", err)
	}
	return path, nil
}
