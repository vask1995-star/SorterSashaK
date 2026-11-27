package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInventoryArchiveUsesNamedSubfolder reproduces the 68-file dry run where
// Inventory archives were spread over the generic multi-route unpack.
func TestInventoryArchiveUsesNamedSubfolder(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 217-07", "Well 118-04")
	cases := []struct{ name, wellDir, sub string }{
		{
			"=WS_#12903322-Inventory-Русское_217-07 27.11.2026.zip",
			"Well 217-07",
			"400_Perform Services/02 MWD/10 Inventory/Inventory-Русское_217-07 27.11.2026",
		},
		{
			"Inventory_Russkoe_118_118-04_27.11.2026.zip",
			"Well 118-04",
			"400_Perform Services/02 MWD/10 Inventory/Inventory_Russkoe_118_118-04_27.11.2026",
		},
	}
	for _, tc := range cases {
		src := writeZipForTest(t, incoming, tc.name,
			map[string]string{"report.xlsx": "xlsx", "photo.jpg": "jpg"})
		want := filepath.Join(wellsRoot, tc.wellDir, filepath.FromSlash(tc.sub))
		dry := d.ProcessFile(src, incoming, true)
		if dry.Status != statusDryRun || !strings.Contains(dry.Message, "[Inventory -> ") {
			t.Errorf("%s: dry-run = %q / %q", tc.name, dry.Status, dry.Message)
		}
		if !strings.Contains(dry.Message, want) {
			t.Errorf("%s: dry-run route = %q, want %q", tc.name, dry.Message, want)
		}
		if strings.Contains(dry.Message, "[Архив распакован:") {
			t.Errorf("%s: generic archive summary leaked: %q", tc.name, dry.Message)
		}

		live := d.ProcessFile(src, incoming, false)
		if live.Status != statusMoved || !strings.Contains(live.Message, "(2 файлов)") {
			t.Errorf("%s: live = %q / %q", tc.name, live.Status, live.Message)
		}
		if _, err := os.Stat(want); err != nil {
			t.Errorf("%s: live did not unpack into %q: %v (%s)", tc.name, want, err, live.Message)
		}
	}
}

// TestCyrillicSectionInParentheses covers RE2 \b failing on "166-07Б(Транспорт)".
func TestCyrillicSectionInParentheses(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 166-07Б")
	name := "Русское месторождение Куст 166 Скважина 166-07Б(Транспорт) оперативная интерпрет.msg"
	src := writeFileForTest(t, incoming, name, "payload")
	res := d.ProcessFile(src, incoming, true)
	want := filepath.Join(wellsRoot, "Well 166-07Б",
		filepath.FromSlash("400_Perform Services/02 MWD/14 E-mails/ИГиРГИ/Транспорт"))
	if got := filepath.Dir(res.TargetPath); got != want {
		t.Fatalf("dir = %q, want %q (%s)", got, want, res.Message)
	}
}

// TestTwoDigitYearDateDoesNotCreateWell keeps "_27_11_26" out of well tokens.
func TestTwoDigitYearDateDoesNotCreateWell(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 118-04", "Well 118-06")
	name := "EMS_Interfield_Русское_118_Русское_146_27_11_26_Source.msg"
	src := writeFileForTest(t, incoming, name, "payload")
	res := d.ProcessFile(src, incoming, true)
	want := filepath.Join(wellsRoot, "Well 118-06",
		filepath.FromSlash("300_Mobilize Resourses/02 EMS/Interfield"))
	if got := filepath.Dir(res.TargetPath); got != want {
		t.Fatalf("dir = %q, want %q (%s, well %q)", got, want, res.Message, res.WellID)
	}
	if !strings.Contains(res.WellID, "Куст 118") {
		t.Errorf("well = %q, want pad 118 fallback", res.WellID)
	}
}
