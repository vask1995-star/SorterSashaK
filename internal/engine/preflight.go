package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// padMarkerPattern keeps a bare pad number from being trusted in free text
// unless the document explicitly talks about a pad or well.
var padMarkerPattern = regexp.MustCompile(`(?i)(куст|скв|well|pad)`)

// deleteByRule removes obsolete files instead of filing them.
func deleteByRule(filePath, fileName string, dryRun bool) models.DispatchResult {
	res := models.DispatchResult{FileName: fileName}
	if dryRun {
		res.Status = statusDryRun
		res.Message = "[УДАЛЕНИЕ ПО ПРАВИЛУ] " + fileName
		return res
	}
	if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
		res.Status, res.Message = statusError, err.Error()
		return res
	}
	res.Status = statusDeleted
	res.Message = "[УДАЛЁН ПО ПРАВИЛУ] " + fileName
	return res
}

// entityFromPDF recovers pad/well from PDF body text when the name carries
// none. A well is always trusted; a bare pad only next to an explicit marker.
func entityFromPDF(filePath string, activePads []string) (string, string) {
	if !strings.EqualFold(filepath.Ext(filePath), ".pdf") {
		return "", ""
	}
	text := parser.ExtractPDFText(filePath)
	if text == "" {
		return "", ""
	}
	pad, well := parser.ExtractPadAndWell(text, activePads)
	if well != "" {
		return pad, well
	}
	if pad != "" && padMarkerPattern.MatchString(text) {
		return pad, ""
	}
	return "", ""
}
