package engine

import (
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// autoNumberFolders force sequence numbering for folders handled out of band.
var autoNumberFolders = []string{"tool test", "сибинтек", "tfo", "winpul"}

// ClassifyFile maps filename onto the first matching category rule.
func ClassifyFile(filename string, rules []models.CategoryRule) (targetSubfolder, run string, autoNumber bool) {
	run = parser.ExtractRun(filename)
	lowerName := strings.ToLower(filename)
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")

	for _, rule := range rules {
		if len(rule.Extensions) > 0 && !hasExtension(rule.Extensions, ext) {
			continue
		}
		if !matchesRule(rule, lowerName) {
			continue
		}

		sub := rule.TargetSubfolder
		if rule.AppendRunSubfolder != "" && run != "" {
			sub += "/" + strings.ReplaceAll(rule.AppendRunSubfolder, "{run}", run)
		}
		return sub, run, rule.AutoNumber || hasAutoNumberFolder(sub)
	}
	return "_UNCLASSIFIED", run, false
}

func matchesRule(rule models.CategoryRule, lowerName string) bool {
	if len(rule.Keywords) == 0 {
		return len(rule.Extensions) > 0
	}
	for _, keyword := range rule.Keywords {
		keyword = strings.ToLower(strings.TrimSpace(keyword))
		if keyword != "" && strings.Contains(lowerName, keyword) {
			return true
		}
	}
	return false
}

func hasAutoNumberFolder(sub string) bool {
	lower := strings.ToLower(sub)
	for _, keyword := range autoNumberFolders {
		if strings.Contains(lower, keyword) {
			return true
		}
	}
	return false
}

func hasExtension(extensions []string, ext string) bool {
	for _, candidate := range extensions {
		candidate = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(candidate)), ".")
		if candidate == ext {
			return true
		}
	}
	return false
}
