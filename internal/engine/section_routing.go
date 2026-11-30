package engine

import (
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// withSectionSubfolder appends a detected hole section to the rule folder.
// The filename is checked first; for mails the body is the fallback source.
func withSectionSubfolder(sub, filePath, fileName string, rule *models.CategoryRule) string {
	if rule == nil || !rule.SectionSubfolder || sub == "_UNCLASSIFIED" {
		return sub
	}
	section := parser.ExtractSectionFromText(fileName, "")
	if section == "" && strings.EqualFold(filepath.Ext(fileName), ".msg") {
		if body, err := parser.ExtractMSGText(filePath); err == nil {
			section = parser.ExtractSectionFromText("", body)
		}
	}
	if section == "" || strings.HasSuffix(sub, "/"+section) || ValidateSafeSegment(section) != nil {
		return sub
	}
	return sub + "/" + section
}
