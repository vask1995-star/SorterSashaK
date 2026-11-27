package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestInventoryArchiveExtractsToNamedSubfolder covers the "-WS_#" inventory
// archive that must unpack into a folder named after the archive itself.
func TestInventoryArchiveExtractsToNamedSubfolder(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 217-07")
	const name = "=WS_#12903322-Inventory-Русское_217-07 27.11.2026.zip"
	src := writeZipForTest(t, incoming, name, map[string]string{
		"Inventory_217-07.xlsx": "inventory payload",
		"docs/inner.pdf":        "inner payload",
	})

	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	wantDir := filepath.Join(wellsRoot, "Well 217-07",
		filepath.FromSlash("400_Perform Services/02 MWD/10 Inventory"),
		"Inventory-Русское_217-07 27.11.2026")
	for _, rel := range []string{"Inventory_217-07.xlsx", filepath.FromSlash("docs/inner.pdf")} {
		if !pathExists(filepath.Join(wantDir, rel)) {
			t.Errorf("archive payload %q was not extracted into %q", rel, wantDir)
		}
	}
	archived := filepath.Join(incoming, processedArchivesDir, name)
	if res.TargetPath != archived || !pathExists(archived) || pathExists(src) {
		t.Errorf("archive target = %q, want %q", res.TargetPath, archived)
	}
}

// TestCleanArchiveNameStripsPrefixAndExtension locks both live archive names.
func TestCleanArchiveNameStripsPrefixAndExtension(t *testing.T) {
	cases := map[string]string{
		"=WS_#12903322-Inventory-Русское_217-07 27.11.2026.zip": "Inventory-Русское_217-07 27.11.2026",
		"Inventory_Russkoe_118_118-04_27.11.2026.zip":           "Inventory_Russkoe_118_118-04_27.11.2026",
	}
	for name, want := range cases {
		if got := cleanArchiveName(name); got != want {
			t.Errorf("cleanArchiveName(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestQCPlotRoutesToMWDOther files QC Plot mails into "02 MWD/15 Other".
func TestQCPlotRoutesToMWDOther(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 131-02")
	const name = "Russkoe Pad 131_Well 131-02_QC Plot Run_200.msg"
	src := writeFileForTest(t, incoming, name, "QC Plot run payload")

	res := d.ProcessFile(src, incoming, false)
	wantDir := filepath.Join(wellsRoot, "Well 131-02",
		filepath.FromSlash("400_Perform Services/02 MWD/15 Other"))
	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if got := filepath.Dir(res.TargetPath); got != wantDir {
		t.Errorf("target dir = %q, want %q", got, wantDir)
	}
}

// TestSectionSubfolderFromMsgBody covers "тек_ забой (Т1)" mails: the section
// comes from the message body and the base folder is the fallback.
func TestSectionSubfolderFromMsgBody(t *testing.T) {
	base := "400_Perform Services/02 MWD/14 E-mails/с куста"

	t.Run("section in body", func(t *testing.T) {
		d, wellsRoot, incoming := newWellSetup(t, "Well 146-06")
		const name = "тек_ забой 1232 м (Т1).msg"
		src := writeFileForTest(t, incoming, name,
			"Русское месторождение, скв. 146-06. Интервал (Транспорт).")
		res := d.ProcessFile(src, incoming, false)
		wantDir := filepath.Join(wellsRoot, "Well 146-06", filepath.FromSlash(base), "Транспорт")
		if res.Status != statusMoved {
			t.Fatalf("status = %q, message = %q", res.Status, res.Message)
		}
		if got := filepath.Dir(res.TargetPath); got != wantDir {
			t.Errorf("target dir = %q, want %q", got, wantDir)
		}
	})

	t.Run("no section falls back", func(t *testing.T) {
		d, wellsRoot, incoming := newWellSetup(t, "Well 146-06")
		const name = "тек_ забой 1232 м (Т1).msg"
		src := writeFileForTest(t, incoming, name,
			"Русское месторождение, скв. 146-06. Интервал 1200-1250 м.")
		res := d.ProcessFile(src, incoming, false)
		wantDir := filepath.Join(wellsRoot, "Well 146-06", filepath.FromSlash(base))
		if res.Status != statusMoved {
			t.Fatalf("status = %q, message = %q", res.Status, res.Message)
		}
		if got := filepath.Dir(res.TargetPath); got != wantDir {
			t.Errorf("target dir = %q, want %q", got, wantDir)
		}
	})
}

// TestIGIRGISectionSubfolder files an ИГиРГИ mail into its section folder.
func TestIGIRGISectionSubfolder(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 146-06")
	const name = "ИГиРГИ_оперативная интерпретация (Транспорт).msg"
	src := writeFileForTest(t, incoming, name,
		"Русское месторождение, скв. 146-06. Оперативная интерпретация.")

	res := d.ProcessFile(src, incoming, false)
	wantDir := filepath.Join(wellsRoot, "Well 146-06",
		filepath.FromSlash("400_Perform Services/02 MWD/14 E-mails/ИГиРГИ"), "Транспорт")
	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if got := filepath.Dir(res.TargetPath); got != wantDir {
		t.Errorf("target dir = %q, want %q", got, wantDir)
	}
}

// TestParamReportsRouteToInsiteReport keeps Param_reports mails out of the
// generic "с куста" email folder.
func TestParamReportsRouteToInsiteReport(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 146-06")
	const name = "Param_reports_Русское 146_скв_ 146-06_Run 100.msg"
	src := writeFileForTest(t, incoming, name, "param reports payload")

	res := d.ProcessFile(src, incoming, false)
	wantDir := filepath.Join(wellsRoot, "Well 146-06",
		filepath.FromSlash("400_Perform Services/02 MWD/06 Insite Read_Parametr report"))
	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if got := filepath.Dir(res.TargetPath); got != wantDir {
		t.Errorf("target dir = %q, want %q", got, wantDir)
	}
}

// TestMVRWearRoutesToMPRJPR files "Наработка МВР" reports into 17 MPR - JPR
// while leaving ДРЗ / Reamer wear reports in the Reliability folder.
func TestMVRWearRoutesToMPRJPR(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 131-02")
	const name = "Russkoe 131-02-200 Наработка МВР-176Т(Титан) №Т19.М183 - 100025077.pdf"
	src := writeFileForTest(t, incoming, name, "mvr wear payload")

	res := d.ProcessFile(src, incoming, false)
	wantDir := filepath.Join(wellsRoot, "Well 131-02",
		filepath.FromSlash("400_Perform Services/01 DD/17 MPR - JPR"))
	if res.Status != statusMoved {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if got := filepath.Dir(res.TargetPath); got != wantDir {
		t.Errorf("target dir = %q, want %q", got, wantDir)
	}

	rules := loadRulesForTest(t)
	for _, other := range []string{"Наработка_ДРЗ.xlsx", "Наработка_Reamer.xlsx"} {
		sub, _, _ := ClassifyFile(other, rules.CategoryRules)
		if !strings.HasPrefix(sub, "400_Perform Services/02 MWD/08 Reliability Export & Sheet") {
			t.Errorf("%s: subfolder = %q, want Reliability Export & Sheet", other, sub)
		}
	}
}
