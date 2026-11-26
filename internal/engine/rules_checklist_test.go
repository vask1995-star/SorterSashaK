package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestChecklistRoutingRules locks the 17-item checklist map onto its folders.
func TestChecklistRoutingRules(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	cases := []struct{ name, sub string }{
		{"154-05 FO-RUS-BUR-SD-401.xlsx", "400_Perform Services/01 DD/08 Bit records"},
		{"Deviation_154-05_10м.xlsx", "400_Perform Services/01 DD/06 Survey"},
		{"SlideRotor_154-05.xlsx", "400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet"},
		{"154-05 CL-RUS-BUR-SD-DD401.pdf", "400_Perform Services/01 DD/16 Cheklist & HMS/400"},
		{"154-05 CL-RUS-BUR-SD-MWD402.pdf", "400_Perform Services/01 DD/16 Cheklist & HMS/400"},
		{"154-05 JSA-RUS-BUR-SD-001A.pdf", "400_Perform Services/01 DD/16 Cheklist & HMS"},
		{"154-05 JSA-RUS-BUR-SD-001B.pdf", "400_Perform Services/01 DD/16 Cheklist & HMS"},
		{"154-05 JSA-RUS-BUR-SD-003 Radiation.pdf", "400_Perform Services/01 DD/16 Cheklist & HMS"},
	}
	wellDir := filepath.Join(wellsRoot, "Well 154-05")
	for _, tc := range cases {
		res := d.ProcessFile(writeFileForTest(t, incoming, tc.name, "payload"), incoming, true)
		want := filepath.Join(wellDir, filepath.FromSlash(tc.sub), tc.name)
		if res.TargetPath != want {
			t.Errorf("%s: target = %q, want %q (%s)", tc.name, res.TargetPath, want, res.Message)
		}
	}
}

// TestBitRecordsOverwrite keeps the cumulative bit record up to date instead of
// creating numbered copies.
func TestBitRecordsOverwrite(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	const name = "Russkoe 154 Bit_Records.xlsx"
	destDir := filepath.Join(wellsRoot, "Well 154-05", filepath.FromSlash("400_Perform Services/01 DD/08 Bit records"))
	writeFileForTest(t, destDir, name, "old bits")
	src := writeFileForTest(t, incoming, name, "new bits")

	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusMoved || !strings.Contains(res.Message, "[ЗАМЕНЁН]") {
		t.Fatalf("status/message = %q / %q", res.Status, res.Message)
	}
	if got := readContent(t, filepath.Join(destDir, name)); got != "new bits" {
		t.Errorf("dest content = %q, want new bits", got)
	}
}

// TestDrillingParametersSlideRotorKeywords covers the new SlideRotor aliases.
func TestDrillingParametersSlideRotorKeywords(t *testing.T) {
	rules := loadRulesForTest(t)
	for _, name := range []string{"SlideRotor_154-05.xlsx", "Slide rotor 154-05.xlsx"} {
		if sub, _, _ := ClassifyFile(name, rules.CategoryRules); sub != ddBase+"/10 Drilling parameters & Slide Sheet" {
			t.Errorf("%s: subfolder = %q", name, sub)
		}
	}
}
