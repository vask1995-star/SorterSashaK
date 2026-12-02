package engine

import (
	"fmt"
	"strings"
)

var rknbkMWDKeys = []string{"performance_report", "deviation", "mwd402", "jsa_003"}

var rknbkBasicKeys = []string{
	"adi", "knbk_xlsx", "knbk_pdf", "bha_report", "drilling_parameters",
	"dd401", "jsa_001a", "jsa_001b", "mpr", "jpr",
}

// applyRKNBKSuggestion flags a run that looks rotary/РКНБК even though the
// checklist detected it as a regular MWD run.
func applyRKNBKSuggestion(card *RunAudit, files []wellFile, opts AuditOptions) {
	if card == nil || card.RKNBK || opts.RKNBK {
		return
	}
	if val, manual := opts.RKNBKRuns[card.Run]; manual && !val {
		return
	}
	if val, manual := opts.RKNBKRuns[strings.TrimSpace(card.Run)]; manual && !val {
		return
	}
	if runHasRKNBKMarker(files, card.Run) {
		card.SuggestedRKNBK = true
		card.RKNBKSuggestionReason = "В файлах рейса найден маркер РКНБК/ротор"
		return
	}
	if !allMWDItemsMissing(card.Items) {
		return
	}
	basicPresent := countBasicDocs(card.Items)
	if basicPresent < 2 || runHasTelemetry(files, card.Run) {
		return
	}
	card.SuggestedRKNBK = true
	card.RKNBKSuggestionReason = fmt.Sprintf(
		"Есть %d базовых документов рейса без MWD/инклинометрии (Performance, Deviation, MWD402, JSA-003)",
		basicPresent)
}

// allMWDItemsMissing reports whether every MWD/инклинометрия item is absent.
func allMWDItemsMissing(items []AuditItem) bool {
	present := make(map[string]bool, len(rknbkMWDKeys))
	for _, item := range items {
		if !hasKey(rknbkMWDKeys, item.Key) {
			continue
		}
		present[item.Key] = true
		if item.Status != auditMissing && item.Status != auditOptional {
			return false
		}
	}
	return len(present) == len(rknbkMWDKeys)
}

// countBasicDocs counts rotary/КНБК documents that are complete or queued.
func countBasicDocs(items []AuditItem) int {
	count := 0
	for _, item := range items {
		if !hasKey(rknbkBasicKeys, item.Key) {
			continue
		}
		if item.Status == auditOK || item.Status == auditInQueue {
			count++
		}
	}
	return count
}

func runHasRKNBKMarker(files []wellFile, run string) bool {
	for _, file := range files {
		if file.run != run {
			continue
		}
		if strings.Contains(file.lower, "ркнбк") || strings.Contains(file.lower, "rknbk") {
			return true
		}
		if strings.Contains(file.lower, "ротор") && !isSlideRotorName(file.lower) {
			return true
		}
	}
	return false
}

func runHasTelemetry(files []wellFile, run string) bool {
	for _, file := range files {
		if file.run == run && hasTelemetryMarker(file.lower) {
			return true
		}
	}
	return false
}

func hasTelemetryMarker(lower string) bool {
	if isSlideRotorName(lower) || strings.Contains(lower, ".las") ||
		strings.Contains(lower, "witsml") || strings.Contains(lower, "телеметр") {
		return true
	}
	return false
}

func isSlideRotorName(lower string) bool {
	return strings.Contains(lower, "sliderotor") || strings.Contains(lower, "slide_rotor") ||
		strings.Contains(lower, "slide rotor")
}

func hasKey(keys []string, key string) bool {
	for _, candidate := range keys {
		if candidate == key {
			return true
		}
	}
	return false
}
