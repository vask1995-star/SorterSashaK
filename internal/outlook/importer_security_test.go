package outlook

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestMsgFileNameGuardsReservedNames(t *testing.T) {
	for _, subj := range []string{"CON", "nul", "AUX", "PRN", "com1", "lpt9", "con.txt"} {
		got := msgFileName(subj, 7)
		if strings.EqualFold(got, subj+".msg") {
			t.Fatalf("msgFileName(%q) = %q, must avoid reserved device name", subj, got)
		}
		if !strings.HasSuffix(got, ".msg") {
			t.Fatalf("msgFileName(%q) = %q, want .msg suffix", subj, got)
		}
	}
}

func TestUniqueNameHandlesStatErrors(t *testing.T) {
	used := map[string]bool{}
	statErr := errors.New("access denied")
	_, err := uniqueNameWithStat(t.TempDir(), "report.msg", used, func(string) (os.FileInfo, error) {
		return nil, statErr
	})
	if err == nil || !errors.Is(err, statErr) {
		t.Fatalf("expected stat error, got %v", err)
	}

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "report.msg"), []byte("x"), 0o644)
	got, err := uniqueNameWithStat(dir, "report.msg", used, os.Lstat)
	if err != nil || got != "report_1.msg" {
		t.Fatalf("uniqueName = (%q, %v), want (report_1.msg, nil)", got, err)
	}
}

func TestApplySavedResultsPreservesSaveAndSaveAsErrors(t *testing.T) {
	results := []models.DispatchResult{
		{FileName: "a.msg", Status: "MOVED", Message: "TFO"},
		{FileName: "b.msg", Status: "MOVED", Message: "TFO"},
	}
	items := []exportItem{{ID: "1", File: "a.msg"}, {ID: "2", File: "b.msg"}}
	raw := []byte(`[
		{"Id":"1","File":"","Error":"SaveAs denied"},
		{"Id":"2","File":"b.msg","Error":"Save category failed: readonly"}
	]`)
	entries, err := decodeSaved(raw)
	if err != nil {
		t.Fatalf("decodeSaved: %v", err)
	}
	saved := map[string]savedWire{}
	for _, e := range entries {
		saved[e.ID] = e
	}
	applySavedResults(results, items, []int{0, 1}, saved, `C:\in`)
	if results[0].Status != "ERROR" || !strings.Contains(results[0].Message, "SaveAs denied") {
		t.Fatalf("SaveAs error hidden: %+v", results[0])
	}
	if results[1].Status != "ERROR" || !strings.Contains(results[1].Message, "Save category failed") {
		t.Fatalf("Save error hidden: %+v", results[1])
	}
}
