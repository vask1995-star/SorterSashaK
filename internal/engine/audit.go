package engine

import (
	"context"
	"path/filepath"
	"strings"
)

const (
	auditOK       = "OK"
	auditInQueue  = "IN_QUEUE"
	auditMissing  = "MISSING"
	auditOptional = "OPTIONAL"
)

// AuditItem is one checklist row for a run or for the whole well.
type AuditItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Ext       string `json:"ext,omitempty"`
	Subfolder string `json:"subfolder"`
	Required  bool   `json:"required"`
	Status    string `json:"status"`
	FileName  string `json:"file_name,omitempty"`
}

// RunAudit groups the checklist of one detected run.
type RunAudit struct {
	Run                   string      `json:"run"`
	Section               string      `json:"section"`
	RKNBK                 bool        `json:"rknbk,omitempty"`
	SuggestedRKNBK        bool        `json:"suggested_rknbk,omitempty"`
	RKNBKSuggestionReason string      `json:"rknbk_suggestion_reason,omitempty"`
	Required              int         `json:"required"`
	Found                 int         `json:"found"`
	Items                 []AuditItem `json:"items"`
}

// WellAudit is the full completeness report for one well.
type WellAudit struct {
	Pad       string      `json:"pad"`
	Well      string      `json:"well"`
	Section   string      `json:"section"`
	RKNBK     bool        `json:"rknbk,omitempty"`
	Runs      []string    `json:"runs"`
	Cards     []RunAudit  `json:"cards"`
	WellItems []AuditItem `json:"well_items"`
}

// AuditOptions tunes the checklist evaluation for a special mode.
type AuditOptions struct {
	RKNBK     bool
	RKNBKRuns map[string]bool
}

// isRunRKNBK reports whether a specific run uses the РКНБК checklist.
func isRunRKNBK(opts AuditOptions, run string) bool {
	if opts.RKNBK {
		return true
	}
	if opts.RKNBKRuns[run] {
		return true
	}
	return opts.RKNBKRuns[strings.TrimSpace(run)]
}

// AuditTarget identifies a well directory selected for auditing.
type AuditTarget struct {
	Pad  string `json:"pad"`
	Well string `json:"well"`
	Dir  string `json:"-"`
}

// AuditWellRuns builds a checklist report for one well directory.
func AuditWellRuns(wellDir, wellID string, queueFiles []string) WellAudit {
	return AuditWellRunsWithOptions(context.Background(), wellDir, wellID, queueFiles, AuditOptions{})
}

// AuditWellRunsContext builds a checklist report while checking ctx between directories.
func AuditWellRunsContext(ctx context.Context, wellDir, wellID string, queueFiles []string) WellAudit {
	return AuditWellRunsWithOptions(ctx, wellDir, wellID, queueFiles, AuditOptions{})
}

// AuditWellRunsWithOptions builds a checklist report honoring the audit mode.
func AuditWellRunsWithOptions(ctx context.Context, wellDir, wellID string, queueFiles []string, opts AuditOptions) WellAudit {
	files := scanWellFilesContext(ctx, wellDir)
	queueFiles = filterQueueForWell(queueFiles, wellID)
	section := detectSection(files)
	runSections := detectRunSections(files)
	runs := detectRuns(files)
	audit := WellAudit{Pad: padOfWell(wellID), Well: wellID, Section: section, RKNBK: opts.RKNBK, Runs: runs}
	for _, run := range runs {
		audit.Cards = append(audit.Cards, auditRun(run, section, files, queueFiles, runSections, opts))
	}
	for _, spec := range auditWellItems {
		audit.WellItems = append(audit.WellItems, evaluateItem(spec, "", section, files, queueFiles, runSections))
	}
	return audit
}

func auditRun(run, section string, files []wellFile, queue []string, runSections map[string]string, opts AuditOptions) RunAudit {
	runRKNBK := isRunRKNBK(opts, run)
	card := RunAudit{Run: run, Section: section, RKNBK: runRKNBK}
	for _, spec := range auditChecklistItems {
		if runRKNBK && spec.ExcludeRKNBK {
			continue
		}
		item := evaluateItem(spec, run, section, files, queue, runSections)
		if item.Required {
			card.Required++
			if item.Status == auditOK {
				card.Found++
			}
		}
		card.Items = append(card.Items, item)
	}
	applyRKNBKSuggestion(&card, files, opts)
	return card
}

func evaluateItem(spec auditItemSpec, run, section string, files []wellFile, queue []string, runSections map[string]string) AuditItem {
	required := itemRequired(spec, section)
	item := AuditItem{Key: spec.Key, Label: spec.Label, Ext: strings.Join(spec.Exts, "/"),
		Subfolder: spec.Subfolder, Required: required, Status: auditOptional}
	if name := findItemFile(files, spec, run, runSections); name != "" {
		item.Status, item.FileName = auditOK, name
		return item
	}
	if name := findInQueue(queue, spec); name != "" {
		item.Status, item.FileName = auditInQueue, name
		return item
	}
	if required {
		item.Status = auditMissing
	}
	return item
}

func findItemFile(files []wellFile, spec auditItemSpec, run string, runSections map[string]string) string {
	fallback := ""
	for _, file := range files {
		if !strings.HasPrefix(file.rel, spec.Subfolder+"/") || !matchesSpec(file, spec) {
			continue
		}
		fileRun := file.run
		if fileRun == "" {
			fileRun = runOfName(file.base)
		}
		if run == "" {
			return file.base
		}
		if fileRun != "" {
			if fileRun == run {
				return file.base
			}
			continue
		}
		if section := sectionOfName(file.lower); section != "" {
			if runSections[run] == section {
				return file.base
			}
			if fallback == "" {
				fallback = file.base
			}
			continue
		}
		if fallback == "" {
			fallback = file.base
		}
	}
	return fallback
}

func findInQueue(queue []string, spec auditItemSpec) string {
	for _, name := range queue {
		lower := strings.ToLower(name)
		if !specExtMatches(lower, spec) {
			continue
		}
		if patternsMatch(lower, spec.Patterns) {
			return filepath.Base(name)
		}
	}
	return ""
}

func matchesSpec(file wellFile, spec auditItemSpec) bool {
	if !specExtMatches(file.lower, spec) {
		return false
	}
	return patternsMatch(file.lower, spec.Patterns)
}

// specExtMatches accepts any of the rule extensions and therefore handles both
// forms such as "JSA...pdf" and "JSA...xlsx.xlsx" (filepath.Ext is last-only).
func specExtMatches(lower string, spec auditItemSpec) bool {
	if len(spec.Exts) == 0 {
		return true
	}
	ext := extOfLower(lower)
	for _, want := range spec.Exts {
		if ext == strings.ToLower(want) {
			return true
		}
	}
	return false
}

func patternsMatch(lower string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		if strings.Contains(lower, strings.ToLower(pattern)) {
			return true
		}
	}
	return false
}

func extOfLower(name string) string {
	return strings.TrimPrefix(filepath.Ext(name), ".")
}
