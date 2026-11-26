package engine

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

// autoNumberFolders force sequence numbering for folders handled out of band.
// Matching is a case-insensitive substring check, so "winpul" also covers
// "03 WinPul_Critical velocity calc" and "tfo" covers "02 TFO/{run}".
var autoNumberFolders = []string{"tool test", "сибинтек", "tfo", "winpul"}

// gluedRunPattern catches "Run200"-style names the separator-bound parser misses.
var gluedRunPattern = regexp.MustCompile(`(?i)(?:run|рейс|r)(\d{2,4})(?:$|[^\p{L}\p{N}])`)

// ClassifyFile maps filename onto the first matching category rule.
func ClassifyFile(filename string, rules []models.CategoryRule) (targetSubfolder, run string, autoNumber bool) {
	sub, run, autoNumber, _ := ClassifyFileRule(filename, rules)
	return sub, run, autoNumber
}

// ClassifyFileRule also reports whether the matched rule deletes the file.
func ClassifyFileRule(filename string, rules []models.CategoryRule) (targetSubfolder, run string, autoNumber, deleteFile bool) {
	return ClassifyFileRuleWithRun(filename, rules, "")
}

// ClassifyFileRuleWithRun lets archive extraction inherit a run number when the
// extracted entry name carries none.
func ClassifyFileRuleWithRun(filename string, rules []models.CategoryRule, runHint string) (targetSubfolder, run string, autoNumber, deleteFile bool) {
	run = parser.ExtractRun(filename)
	if run == "" {
		if match := gluedRunPattern.FindStringSubmatch(filename); match != nil {
			run = match[1]
		}
	}
	if run == "" {
		run = runHint
	}
	for _, rule := range rules {
		if !ruleMatchesFile(rule, filename) {
			continue
		}
		if rule.Delete {
			return "", run, false, true
		}

		folderRun := runForFolder(rule, run)
		if rule.RunSubfolder && folderRun == "" {
			folderRun = impliedChecklistRun(filename)
		}
		sub := expandRunFolder(rule.TargetSubfolder, folderRun)
		if rule.RunSubfolder && folderRun != "" && !strings.Contains(rule.TargetSubfolder, "{run}") {
			sub += "/" + folderRun
		}
		if rule.AppendRunSubfolder != "" && run != "" {
			sub += "/" + strings.ReplaceAll(rule.AppendRunSubfolder, "{run}", run)
		}
		return sub, run, rule.AutoNumber || hasAutoNumberFolder(sub), false
	}
	return "_UNCLASSIFIED", run, false, false
}

// findRule returns the first rule that matches a filename, or nil.
func findRule(filename string, rules []models.CategoryRule) *models.CategoryRule {
	for i := range rules {
		if ruleMatchesFile(rules[i], filename) {
			return &rules[i]
		}
	}
	return nil
}

func ruleMatchesFile(rule models.CategoryRule, filename string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	if len(rule.Extensions) > 0 && !hasExtension(rule.Extensions, ext) {
		return false
	}
	return matchesRule(rule, strings.ToLower(filename))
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

// runForFolder returns the run value used in the destination folder. Rules with
// run_subfolder group 3-digit runs by hundreds (Run210 -> 200) so one folder
// collects a whole run bucket; 1-2 digit runs keep their exact value.
func runForFolder(rule models.CategoryRule, run string) string {
	if !rule.RunSubfolder {
		return run
	}
	return hundredsBucket(run)
}

// impliedChecklistRun maps 400-run checklist form codes onto their run folder
// when the filename carries no explicit "Run 400" / "Рейс 400" token.
func impliedChecklistRun(filename string) string {
	lower := strings.ToLower(filename)
	if strings.Contains(lower, "dd401") || strings.Contains(lower, "mwd402") {
		return "400"
	}
	return ""
}

func hundredsBucket(run string) string {
	n, err := strconv.Atoi(run)
	if err != nil || n < 100 {
		return run
	}
	return strconv.Itoa(n / 100 * 100)
}

// expandRunFolder substitutes {run} in a target path. Unknown runs drop the
// placeholder segment so no literal "{run}" folder is ever created.
func expandRunFolder(sub, run string) string {
	if !strings.Contains(sub, "{run}") {
		return sub
	}
	segments := strings.Split(sub, "/")
	kept := make([]string, 0, len(segments))
	for _, segment := range segments {
		switch {
		case !strings.Contains(segment, "{run}"):
			kept = append(kept, segment)
		case run != "":
			kept = append(kept, strings.ReplaceAll(segment, "{run}", run))
		}
	}
	if len(kept) == 0 {
		return "_UNCLASSIFIED"
	}
	return strings.Join(kept, "/")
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
