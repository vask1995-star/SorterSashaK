package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const auditHistoryChecklist = "400_Perform Services/01 DD/16 Cheklist & HMS"

// TestAuditHistoryDelta checks the first/second audit delta and persistence.
func TestAuditHistoryDelta(t *testing.T) {
	srv, dir := newTestServer(t)
	wellDir := filepath.Join(dir, "wells", "Well 101-05")
	writeFile := func(rel string) {
		t.Helper()
		full := filepath.Join(wellDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte("payload"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	getAudit := func() auditResponse {
		t.Helper()
		var resp auditResponse
		if code := doMethod(t, srv, http.MethodGet, "/api/audit?well=101-05", "", &resp); code != http.StatusOK {
			t.Fatalf("audit: %d", code)
		}
		if len(resp.Wells) != 1 {
			t.Fatalf("wells = %d, want 1", len(resp.Wells))
		}
		return resp
	}

	writeFile(auditHistoryChecklist + "/400/CL-RUS-BUR-SD-DD401.pdf")
	if code := doJSON(t, srv, "/api/scan",
		`{"base_wells_root":`+quote(filepath.Join(dir, "wells"))+`}`, nil); code != http.StatusOK {
		t.Fatalf("scan: %d", code)
	}

	if first := getAudit(); first.Delta != nil {
		t.Fatalf("first audit delta = %+v, want nil", first.Delta)
	}

	historyPath := filepath.Join(dir, auditHistoryFileName)
	firstHistory := readAuditHistory(t, historyPath)
	if snap, ok := firstHistory.Wells["101-05"]; !ok || snap.CheckedAt == "" {
		t.Fatalf("history snapshot missing: %+v", firstHistory.Wells)
	}

	// Resolve Deviation for run 400 and add a fresh run 500 with missing rows.
	writeFile("400_Perform Services/01 DD/03 Survey/Deviation_400.xlsx")
	writeFile(auditHistoryChecklist + "/500/CL-RUS-BUR-SD-DD401.pdf")

	second := getAudit()
	if second.Delta == nil {
		t.Fatal("second audit delta = nil, want resolved/added")
	}
	if second.Delta.PrevCheckedAt == "" {
		t.Error("prev_checked_at is empty, want previous timestamp")
	}
	if !hasDeltaItem(second.Delta.Resolved, "400", "deviation") {
		t.Errorf("resolved = %+v, want deviation/400", second.Delta.Resolved)
	}
	if len(second.Delta.Added) == 0 {
		t.Error("added is empty, want new run 500 missing rows")
	}

	secondHistory := readAuditHistory(t, historyPath)
	snap, ok := secondHistory.Wells["101-05"]
	if !ok {
		t.Fatalf("history snapshot lost after second audit: %+v", secondHistory.Wells)
	}
	if snap.CheckedAt != second.GeneratedAt {
		t.Errorf("checked_at = %q, want %q", snap.CheckedAt, second.GeneratedAt)
	}
	for _, entry := range snap.Missing {
		if entry.Run == "400" && entry.Key == "deviation" {
			t.Errorf("deviation still missing in history: %+v", entry)
		}
	}
}

func readAuditHistory(t *testing.T, path string) auditHistoryFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read history: %v", err)
	}
	var history auditHistoryFile
	if err := json.Unmarshal(data, &history); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	return history
}

func hasDeltaItem(items []AuditDeltaItem, run, key string) bool {
	for _, item := range items {
		if item.Run == run && item.Key == key {
			return true
		}
	}
	return false
}
