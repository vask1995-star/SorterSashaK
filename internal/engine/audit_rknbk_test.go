package engine

import (
	"context"
	"path/filepath"
	"testing"
)

// rknbkExcludedKeys must disappear from the run card in РКНБК mode.
var rknbkExcludedKeys = []string{"performance_report", "deviation", "mwd402", "jsa_003"}

// TestAuditRKNBK220 verifies the РКНБК checklist of a 220.7 run.
func TestAuditRKNBK220(t *testing.T) {
	wellDir := t.TempDir()
	write := func(sub, name string) {
		writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(sub)), name, "payload")
	}
	write("400_Perform Services/01 DD/04 Actual BHA", "КНБК_220.7mm.xlsx")
	write(auditChecklist+"/400", "CL-RUS-BUR-SD-DD401.pdf")
	write(auditChecklist+"/400", "JSA-RUS-BUR-SD-001A.pdf")

	audit := AuditWellRunsWithOptions(context.Background(), wellDir, "154-05", nil,
		AuditOptions{RKNBK: true})
	if audit.Section != "220.7" {
		t.Fatalf("section = %q, want 220.7", audit.Section)
	}
	if !audit.RKNBK {
		t.Error("WellAudit.RKNBK = false, want true")
	}
	card := auditCard(t, audit, "400")
	if !card.RKNBK {
		t.Error("RunAudit.RKNBK = false, want true")
	}
	if len(card.Items) != 13 {
		t.Errorf("items = %d, want 13", len(card.Items))
	}
	if card.Required != 10 {
		t.Errorf("required = %d, want 10", card.Required)
	}
	assertExcludedKeys(t, card)
}

// TestAuditRKNBK295 verifies the РКНБК checklist of a 295.3 run.
func TestAuditRKNBK295(t *testing.T) {
	wellDir := t.TempDir()
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/04 Actual BHA")),
		"КНБК_295.3mm.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditChecklist+"/400")),
		"CL-RUS-BUR-SD-DD401.pdf", "payload")

	audit := AuditWellRunsWithOptions(context.Background(), wellDir, "154-05", nil,
		AuditOptions{RKNBK: true})
	if audit.Section != "295.3" {
		t.Fatalf("section = %q, want 295.3", audit.Section)
	}
	card := auditCard(t, audit, "400")
	if len(card.Items) != 13 {
		t.Errorf("items = %d, want 13", len(card.Items))
	}
	if card.Required != 9 {
		t.Errorf("required = %d, want 9", card.Required)
	}
	assertExcludedKeys(t, card)
}

// TestAuditRKNBKOFFKeepsAllItems compares РКНБК against the full checklist.
func TestAuditRKNBKOFFKeepsAllItems(t *testing.T) {
	wellDir := t.TempDir()
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/04 Actual BHA")),
		"КНБК_220.7mm.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditChecklist+"/400")),
		"CL-RUS-BUR-SD-DD401.pdf", "payload")

	full := AuditWellRuns(wellDir, "154-05", nil)
	if full.RKNBK {
		t.Error("WellAudit.RKNBK = true, want false by default")
	}
	fullCard := auditCard(t, full, "400")
	if len(fullCard.Items) != 17 {
		t.Errorf("items = %d, want 17 without РКНБК", len(fullCard.Items))
	}
	if fullCard.Required != 13 {
		t.Errorf("required = %d, want 13 without РКНБК", fullCard.Required)
	}
	for _, key := range rknbkExcludedKeys {
		if item := auditItem(fullCard, key); item.Key != key {
			t.Errorf("%s missing from the full checklist", key)
		}
	}

	rknbk := AuditWellRunsWithOptions(context.Background(), wellDir, "154-05", nil,
		AuditOptions{RKNBK: true})
	if fullCard.Required <= auditCard(t, rknbk, "400").Required {
		t.Errorf("РКНБК must require fewer items than the full checklist")
	}
}

func assertExcludedKeys(t *testing.T, card RunAudit) {
	t.Helper()
	keys := make(map[string]bool, len(card.Items))
	for _, item := range card.Items {
		keys[item.Key] = true
	}
	for _, key := range rknbkExcludedKeys {
		if keys[key] {
			t.Errorf("%s must be excluded in РКНБК mode", key)
		}
	}
}
