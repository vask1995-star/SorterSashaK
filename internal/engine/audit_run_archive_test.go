package engine

import (
	"path/filepath"
	"testing"
)

// TestAuditRun100ArchiveDocuments verifies that run-less documents in 03 Survey,
// 04 Actual BHA and 13 Fishing diagrams mark the 295.3 run (100) as OK.
func TestAuditRun100ArchiveDocuments(t *testing.T) {
	wellDir := t.TempDir()
	write := func(sub, name string) {
		writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(sub)), name, "payload")
	}
	const dd = "400_Perform Services/01 DD"
	write(dd+"/16 Cheklist & HMS/100", "Russkoe 217-07-100 CL-RUS-BUR-SD-DD401 295.3.pdf")
	write(dd+"/03 Survey", "RUSS_217_217-07_CND_INCL_MD_474м (10м).xlsx")
	write(dd+"/13 Fishing diagrams", "Russkoe 217-07-100 Fishing_КНБК№2_295.3mm_кондуктор_ВЗД_ЕМ.xlsx")
	write(dd+"/04 Actual BHA", "Russkoe_217-07_КНБК №2_295.3mm_кондуктор_ЕМ.pdf")

	audit := AuditWellRuns(wellDir, "217-07", nil)
	if audit.Section != "295.3" {
		t.Fatalf("section = %q, want 295.3", audit.Section)
	}
	card := auditCard(t, audit, "100")
	for _, key := range []string{"deviation", "knbk_pdf", "fishing"} {
		item := auditItem(card, key)
		if item.Status != auditOK {
			t.Errorf("%s = %s / %q, want OK", key, item.Status, item.FileName)
		}
	}
}
