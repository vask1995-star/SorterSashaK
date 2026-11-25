package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPDFContentFallbackResolvesWell covers "Наработка ДР3-120 ...": the name
// carries only a serial number, so the well must come from the PDF body.
func TestPDFContentFallbackResolvesWell(t *testing.T) {
	root := t.TempDir()
	wells, incoming := filepath.Join(root, "wells"), filepath.Join(root, "in")
	for _, dir := range []string{filepath.Join(wells, "Well 34-02"), incoming} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wells); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}

	const name = "Наработка ДР3-120 №250-100012241_.pdf"
	src := writeFileForTest(t, incoming, name, pdfWithText("Русское 34-02 Наработка ВЗД"))
	res := d.ProcessFile(src, incoming, false)

	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q, want %q", res.Status, res.Message, statusMoved)
	}
	if res.WellID != "34-02" {
		t.Errorf("WellID = %q, want %q", res.WellID, "34-02")
	}
	wantDir := filepath.Join(wells, "Well 34-02",
		filepath.FromSlash(ddBase+"/17 MPR - JPR/Наработка ВЗД"))
	if got := filepath.Dir(res.TargetPath); got != wantDir {
		t.Errorf("target dir = %q, want %q", got, wantDir)
	}
}

// TestPDFContentFallbackIgnoresBareNumber keeps a date from becoming a pad.
func TestPDFContentFallbackIgnoresBareNumber(t *testing.T) {
	root := t.TempDir()
	wells, incoming := filepath.Join(root, "wells"), filepath.Join(root, "in")
	for _, dir := range []string{filepath.Join(wells, "Well 25-09"), incoming} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wells); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}

	const name = "Наработка ДР3-120 №250-100012241_.pdf"
	src := writeFileForTest(t, incoming, name, pdfWithText("Дата 25.11.2026 без привязки"))
	res := d.ProcessFile(src, incoming, true)

	if res.Status != statusDryRun {
		t.Fatalf("status = %q, want %q", res.Status, statusDryRun)
	}
	if !strings.Contains(filepath.ToSlash(res.TargetPath), "UNKNOWN_PAD_OR_WELL") {
		t.Errorf("target = %q, want UNKNOWN_PAD_OR_WELL", res.TargetPath)
	}
}

func pdfWithText(text string) string {
	return "%PDF-1.4\n1 0 obj\n<< >>\nstream\n" +
		"BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET\n" +
		"endstream\nendobj\n%%EOF\n"
}
