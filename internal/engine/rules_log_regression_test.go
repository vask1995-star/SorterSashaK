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

// TestInventoryArchiveStripsFullDateAndTrailingEquals reproduces the
// "25-27.11.2026=" archive: the full date must be removed before pad/well
// matching, and the trailing "=" must not leak into the target folder name.
func TestInventoryArchiveStripsFullDateAndTrailingEquals(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 25-08", "Well 25-09")
	const name = "=WS_#10599747-Inventory-Русское-25-27.11.2026=.zip"
	src := writeZipForTest(t, incoming, name, map[string]string{"report.xlsx": "xlsx"})
	sub := "400_Perform Services/02 MWD/10 Inventory/Inventory-Русское-25-27.11.2026"
	want := filepath.Join(wellsRoot, "Well 25-09", filepath.FromSlash(sub))

	dry := d.ProcessFile(src, incoming, true)
	if dry.Status != statusDryRun || !strings.Contains(dry.Message, want) {
		t.Fatalf("dry-run = %q / %q, want route %q", dry.Status, dry.Message, want)
	}
	if dry.WellID != "Куст 25 -> Последняя скв" {
		t.Errorf("well = %q, want pad 25 latest-well fallback", dry.WellID)
	}
	if strings.Contains(dry.Message, want+"=") || pathExists(want+"=") {
		t.Errorf("trailing '=' leaked into folder: %q", dry.Message)
	}

	live := d.ProcessFile(src, incoming, false)
	if live.Status != statusMoved {
		t.Fatalf("live = %q / %q", live.Status, live.Message)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("live did not unpack into %q: %v (%s)", want, err, live.Message)
	}
}

// TestInventoryArchiveQuarantinesUnresolvedWell keeps an archive intact under
// _UNRESOLVED/WELL_NOT_FOUND_ON_DISK and never unpacks it when the well is
// absent from disk.
func TestInventoryArchiveQuarantinesUnresolvedWell(t *testing.T) {
	d, _, incoming := newWellSetup(t, "Well 25-08", "Well 25-09")
	d.Rules.ActivePads = append(d.Rules.ActivePads, "999")
	const name = "=WS_#10599747-Inventory-Русское_999-99 27.11.2026.zip"
	src := writeZipForTest(t, incoming, name, map[string]string{"report.xlsx": "xlsx"})
	wantDir := filepath.Join(incoming, "_UNRESOLVED", "WELL_NOT_FOUND_ON_DISK", "WELL_999-99")

	dry := d.ProcessFile(src, incoming, true)
	if dry.Status != statusDryRun || filepath.Dir(dry.TargetPath) != wantDir {
		t.Fatalf("dry-run = %q / %q, target dir %q, want %q",
			dry.Status, dry.Message, filepath.Dir(dry.TargetPath), wantDir)
	}

	live := d.ProcessFile(src, incoming, false)
	if live.Status != statusQuarantine || filepath.Dir(live.TargetPath) != wantDir {
		t.Fatalf("live = %q / %q, target dir %q, want quarantine in %q",
			live.Status, live.Message, filepath.Dir(live.TargetPath), wantDir)
	}
	if _, err := os.Stat(filepath.Join(wantDir, name)); err != nil {
		t.Errorf("archive was not kept intact: %v (%s)", err, live.Message)
	}
	if pathExists(filepath.Join(wantDir, "report.xlsx")) {
		t.Errorf("unresolved archive was unpacked into %q", wantDir)
	}
	if pathExists(filepath.Join(incoming, processedArchivesDir)) {
		t.Errorf("unresolved archive was moved to %q", processedArchivesDir)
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

// TestNarabotkaRoutesToMPRJPR keeps Наработка reports in 01 DD/17 MPR - JPR;
// only "Reliability Data Sheet" files stay in the Reliability export folder.
func TestNarabotkaRoutesToMPRJPR(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 118-04", "Well 217-06", "Well 217-07")
	const mprJPR = "400_Perform Services/01 DD/17 MPR - JPR"
	const reliability = "400_Perform Services/02 MWD/08 Reliability Export & Sheet"
	cases := []struct{ name, want string }{
		{"Russkoe 118-04-200 Наработка SM-700.7859 (ВНИИБТ)_57 - 100027225.pdf", mprJPR},
		{"Russkoe 217-07-100 Наработка ДР-240 М 34.64_OK_sn_2504_003_100655144.pdf", mprJPR},
		{"Reliability Data Sheet_Russkoe_Pad 217_Well 217-06.xls", reliability},
	}
	for _, tc := range cases {
		src := writeFileForTest(t, incoming, tc.name, "payload")
		res := d.ProcessFile(src, incoming, true)
		if res.Status != statusDryRun {
			t.Errorf("%s: status = %q, want dry-run (%s)", tc.name, res.Status, res.Message)
		}
		dir := filepath.Clean(filepath.Dir(res.TargetPath))
		if want := filepath.FromSlash(tc.want); !strings.HasSuffix(dir, want) {
			t.Errorf("%s: dir = %q, want suffix %q (%s)", tc.name, dir, want, res.Message)
		}
		if !strings.HasPrefix(dir, filepath.Clean(wellsRoot)) {
			t.Errorf("%s: target %q outside wells root %q", tc.name, dir, wellsRoot)
		}
	}
}

// TestWellInfoRoutesToTFOWellInfo keeps "Well Info" messages in the TFO
// Well info folder instead of a numbered run bucket.
func TestWellInfoRoutesToTFOWellInfo(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-06")
	const name = "1 Русское 154_154-06_Well Info.msg"
	res := d.ProcessFile(writeFileForTest(t, incoming, name, "payload"), incoming, true)
	if res.Status != statusDryRun {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	want := filepath.Join(wellsRoot, "Well 154-06",
		filepath.FromSlash("400_Perform Services/02 MWD/02 TFO/Well info"))
	if got := filepath.Dir(res.TargetPath); got != want {
		t.Errorf("target dir = %q, want %q (%s)", got, want, res.Message)
	}
	if !strings.Contains(res.WellID, "154-06") {
		t.Errorf("well = %q, want 154-06", res.WellID)
	}
}
