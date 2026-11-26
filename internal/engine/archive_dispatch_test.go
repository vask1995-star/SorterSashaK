package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestZipArchiveDispatchInheritsWellAndRun unpacks a multi-file field report
// archive, routes its entries and archives the source file.
func TestZipArchiveDispatchInheritsWellAndRun(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	const name = "Русское 154-05 Рейс 400.zip"
	src := writeZipForTest(t, incoming, name, map[string]string{
		"Deviation 10м.xlsx":         "deviation payload",
		"CL-RUS-BUR-SD-DD401.pdf":    "checklist payload",
		"Unrelated_notes_154-05.pdf": "fishing payload",
	})

	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if !strings.Contains(res.Message, "Архив распакован") {
		t.Errorf("message = %q, want archive summary", res.Message)
	}

	wellDir := filepath.Join(wellsRoot, "Well 154-05")
	wantSurvey := filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/06 Survey"), "Deviation 10м.xlsx")
	wantChecklist := filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/16 Cheklist & HMS/400"), "CL-RUS-BUR-SD-DD401.pdf")
	for _, path := range []string{wantSurvey, wantChecklist} {
		if !pathExists(path) {
			t.Errorf("extracted file %q was not routed", path)
		}
	}

	archived := filepath.Join(incoming, processedArchivesDir, name)
	if res.TargetPath != archived {
		t.Errorf("archive target = %q, want %q", res.TargetPath, archived)
	}
	if !pathExists(archived) || pathExists(src) {
		t.Errorf("archive was not moved to %s", processedArchivesDir)
	}
}

// TestDedicatedZipChecklistStaysPacked keeps Check List archives whole.
func TestDedicatedZipChecklistStaysPacked(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	const name = "Check List Рейс 400.zip"
	src := writeZipForTest(t, incoming, name, map[string]string{"154-05_Checklist.pdf": "pdf"})
	res := d.ProcessFile(src, incoming, false)
	want := filepath.Join(wellsRoot, "Well 154-05",
		filepath.FromSlash("400_Perform Services/01 DD/16 Cheklist & HMS/400"), name)
	if res.Status != statusMoved || res.TargetPath != want || !pathExists(want) {
		t.Fatalf("status/target = %q / %q, want %q", res.Status, res.TargetPath, want)
	}
	if pathExists(filepath.Join(incoming, processedArchivesDir, name)) {
		t.Errorf("dedicated checklist archive must not be unpacked")
	}
}
