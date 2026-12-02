package engine

import "testing"

func missingMWDItems() []AuditItem {
	items := make([]AuditItem, 0, len(rknbkMWDKeys))
	for _, key := range rknbkMWDKeys {
		items = append(items, AuditItem{Key: key, Status: auditMissing})
	}
	return items
}

func okBasicItems(keys ...string) []AuditItem {
	items := make([]AuditItem, 0, len(keys))
	for _, key := range keys {
		items = append(items, AuditItem{Key: key, Status: auditOK})
	}
	return items
}

func hintTestCard(items []AuditItem) *RunAudit {
	return &RunAudit{Run: "400", Items: items}
}

// TestRKNBKSuggestionRotaryRun verifies a run with basic rotary docs only.
func TestRKNBKSuggestionRotaryRun(t *testing.T) {
	card := hintTestCard(append(missingMWDItems(),
		okBasicItems("knbk_xlsx", "bha_report", "dd401", "jsa_001a")...))
	applyRKNBKSuggestion(card, nil, AuditOptions{})
	if !card.SuggestedRKNBK {
		t.Fatal("SuggestedRKNBK = false, want true")
	}
	if card.RKNBKSuggestionReason == "" {
		t.Error("RKNBKSuggestionReason is empty")
	}
}

// TestRKNBKSuggestionEmptyRun verifies a run without enough basic docs.
func TestRKNBKSuggestionEmptyRun(t *testing.T) {
	card := hintTestCard(append(missingMWDItems(), okBasicItems("knbk_xlsx")...))
	applyRKNBKSuggestion(card, nil, AuditOptions{})
	if card.SuggestedRKNBK {
		t.Error("SuggestedRKNBK = true, want false")
	}
}

// TestRKNBKSuggestionMWDRun verifies a run with MWD telemetry is not hinted.
func TestRKNBKSuggestionMWDRun(t *testing.T) {
	card := hintTestCard(append(missingMWDItems(),
		okBasicItems("knbk_xlsx", "bha_report", "dd401")...))
	card.Items = append(card.Items, AuditItem{Key: "performance_report", Status: auditOK})
	applyRKNBKSuggestion(card, nil, AuditOptions{})
	if card.SuggestedRKNBK {
		t.Error("SuggestedRKNBK = true, want false")
	}
}

// TestRKNBKSuggestionManualOff verifies an explicit false suppresses the hint.
func TestRKNBKSuggestionManualOff(t *testing.T) {
	card := hintTestCard(append(missingMWDItems(),
		okBasicItems("knbk_xlsx", "bha_report", "dd401", "jsa_001a")...))
	applyRKNBKSuggestion(card, nil, AuditOptions{RKNBKRuns: map[string]bool{"400": false}})
	if card.SuggestedRKNBK {
		t.Error("SuggestedRKNBK = true, want false")
	}
}

// TestRKNBKSuggestionFileMarker verifies РКНБК markers and SlideRotor exclusion.
func TestRKNBKSuggestionFileMarker(t *testing.T) {
	card := hintTestCard(missingMWDItems())
	slide := wellFile{base: "SlideRotor_400.xlsx", lower: "400_perform services/sliderotor_400.xlsx", run: "400"}
	applyRKNBKSuggestion(card, []wellFile{slide}, AuditOptions{})
	if card.SuggestedRKNBK {
		t.Error("SuggestedRKNBK = true for SlideRotor, want false")
	}

	marker := wellFile{base: "РКНБК_400.xlsx", lower: "400_perform services/ркнбк_400.xlsx", run: "400"}
	applyRKNBKSuggestion(card, []wellFile{slide, marker}, AuditOptions{})
	if !card.SuggestedRKNBK {
		t.Fatal("SuggestedRKNBK = false for РКНБК marker, want true")
	}
	if card.RKNBKSuggestionReason != "В файлах рейса найден маркер РКНБК/ротор" {
		t.Errorf("reason = %q", card.RKNBKSuggestionReason)
	}
}
