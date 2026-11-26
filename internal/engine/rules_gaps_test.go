package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestClassifyRegressionGaps locks the routing of real files that used to fall
// into _UNRESOLVED/UNCLASSIFIED_RULES or the wrong category folder.
func TestClassifyRegressionGaps(t *testing.T) {
	rules := loadRulesForTest(t)
	cases := map[string]string{
		"34-02-500 BHA Perfomance.pdf": ddBase + "/05 BHA reports",
		"Русское_34-02-500_КНБК№5_155.6mm_горизонт FB_ВЗД_LWD.xlsx": ddBase + "/04 Actual BHA",
		"Русское_34-02-500_КНБК№5_155.6mm_горизонт FB_ВЗД_ LWD.pdf": ddBase + "/04 Actual BHA",
		"34-02-500 Jar Performance #11118038.pdf":                   ddBase + "/17 MPR - JPR/JPR",
		"Russkoe 34-02 EOWR.doc": "600_Complete Reports/02 EOWR/2 - FINAL REPORT",
		"Russkoe 34-02-500 Фотофишинг_155.6mm_ВЗД_LWD.pdf":                      ddBase + "/13 Fishing diagrams",
		"Fishing_34_34-02_КНБК №4_155.6 .xlsx.xlsm":                             ddBase + "/13 Fishing diagrams",
		"Форма_Фото сборки_КНБК№5_Русское КП34 Скв34-02_155.6mm_FB_ВЗД_LWD.pdf": ddBase + "/13 Fishing diagrams",
		"TNG-RUS-34-02-1-Performance report-155.6-Run 500-MD 2020.xlsx":         ddBase + "/10 Drilling parameters & Slide Sheet",
		"RUSS_34_34-02_BS_INCL_MD_2020м.xlsx":                                   ddBase + "/03 Survey",
		"Russkoe_Pad 34_Well 34-02_Reliability Data Sheet.xls":                  mwdBase + "/08 Reliability Export & Sheet",
		"Наработка ДР3-120 №250-100012241_.pdf":                                 ddBase + "/17 MPR - JPR/Наработка ВЗД",
	}

	for name, want := range cases {
		if sub, _, _ := ClassifyFile(name, rules.CategoryRules); sub != want {
			t.Errorf("%s: subfolder = %q, want %q", name, sub, want)
		}
	}
}

// TestDeleteRuleMatchesObsoleteAct guards the obsolete equipment act: it must
// be flagged for deletion instead of being filed under Assets.
func TestDeleteRuleMatchesObsoleteAct(t *testing.T) {
	rules := loadRulesForTest(t)
	const name = "Русское_КП-34_скв.34-02_Секция 155.6мм АКТ о наличии оборудования.pdf"

	_, _, _, deleteFile := ClassifyFileRule(name, rules.CategoryRules)
	if !deleteFile {
		t.Fatalf("%s: delete flag = false, want true", name)
	}
	if sub, _, _ := ClassifyFile(name, rules.CategoryRules); sub == ddBase+"/11 Assets" {
		t.Errorf("%s: still routed to Assets", name)
	}
}

// TestDeleteRuleRequiresEquipmentAct ensures ordinary acts are still filed.
func TestDeleteRuleRequiresEquipmentAct(t *testing.T) {
	rules := loadRulesForTest(t)
	const name = "2026.11.24_Русское_КП-25_скв_25-09 Акт АВР по ННБ.xlsx"
	if _, _, _, deleteFile := ClassifyFileRule(name, rules.CategoryRules); deleteFile {
		t.Fatalf("%s: must not be deleted", name)
	}
}

// TestSerialLookupResolvesWell covers a run report with no pad/well in its name
// or text: the well comes from the equipment serial of sibling/archived files.
func TestSerialLookupResolvesWell(t *testing.T) {
	const (
		target  = "Наработка ДР3-120 №250-100012241_.pdf"
		sibling = "34-02-500 MPR #250_100012241.pdf"
		note    = "[Серийник 250-100012241 -> Скв 34-02]"
	)
	wantDir := filepath.Join(ddBase, "17 MPR - JPR", "Наработка ВЗД")

	t.Run("incoming sibling", func(t *testing.T) {
		d, wellDir, incoming := newSerialSetup(t)
		writeFileForTest(t, incoming, sibling, "sibling payload")
		assertSerialRoute(t, d, writeFileForTest(t, incoming, target, "run report"), incoming, wellDir, wantDir, note)
	})

	t.Run("archive file", func(t *testing.T) {
		d, wellDir, incoming := newSerialSetup(t)
		archive := filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/17 MPR - JPR/MPR"))
		writeFileForTest(t, archive, sibling, "archived payload")
		assertSerialRoute(t, d, writeFileForTest(t, incoming, target, "run report"), incoming, wellDir, wantDir, note)
	})
}

// TestDeckMEMRTRouting locks Deck-to-Tool-Test run bucketing, MEM field data
// and RT correspondence routing.
func TestDeckMEMRTRouting(t *testing.T) {
	rules := loadRulesForTest(t)
	const (
		toolTest200 = mwdBase + "/04 Tool Test/200"
		eowrField   = "600_Complete Reports/02 EOWR/1 - Field data"
		kustaMails  = mwdBase + "/14 E-mails/с куста"
	)
	cases := map[string]string{
		"1 Deck-Russkoe25-25-09-Транспорт-Run210.msg":     toolTest200,
		"2 RE_ Deck-Russkoe25-25-09-Транспорт-Run210.msg": toolTest200,
		"RUSS_25_25-09_KND_MEM_MD_476m.msg":               eowrField,
		"RUSS_25_25-09_KND_RT_MD_476m.msg":                kustaMails,
	}
	for name, want := range cases {
		sub, _, _ := ClassifyFile(name, rules.CategoryRules)
		if sub != want {
			t.Errorf("%s: subfolder = %q, want %q", name, sub, want)
		}
	}
}

// TestRunBucketingKeepsFileNames ensures run_subfolder does not rename files:
// manual "1 "/"2 " prefixes and the original name survive the move.
func TestRunBucketingKeepsFileNames(t *testing.T) {
	rules := loadRulesForTest(t)
	names := []string{
		"1 Deck-Russkoe25-25-09-Транспорт-Run210.msg",
		"2 RE_ Deck-Russkoe25-25-09-Транспорт-Run210.msg",
		"RUSS_25_25-09_KND_RT_MD_476m.msg",
	}
	for _, name := range names {
		sub, _, auto := ClassifyFile(name, rules.CategoryRules)
		dest := filepath.Join(t.TempDir(), filepath.FromSlash(sub))
		if got := filepath.Base(ResolveTargetFilename(name, dest, auto)); got != name {
			t.Errorf("%s: target name = %q, want %q", name, got, name)
		}
	}
}

// TestHundredsBucket covers run_subfolder bucketing boundaries.
func TestHundredsBucket(t *testing.T) {
	cases := map[string]string{
		"210": "200", "200": "200", "500": "500", "299": "200",
		"99": "99", "5": "5", "": "",
	}
	for in, want := range cases {
		if got := hundredsBucket(in); got != want {
			t.Errorf("hundredsBucket(%q) = %q, want %q", in, got, want)
		}
	}
}

func newSerialSetup(t *testing.T) (*Dispatcher, string, string) {
	t.Helper()
	root := t.TempDir()
	const wellDirName = "Well 34-02"
	wellsRoot, incoming := filepath.Join(root, "wells"), filepath.Join(root, "incoming")
	if err := os.MkdirAll(filepath.Join(wellsRoot, wellDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}
	return d, filepath.Join(wellsRoot, wellDirName), incoming
}

func assertSerialRoute(t *testing.T, d *Dispatcher, src, incoming, wellDir, wantDir, note string) {
	t.Helper()
	res := d.ProcessFile(src, incoming, true)
	if res.Status != statusDryRun {
		t.Fatalf("status = %q, want %q (%s)", res.Status, statusDryRun, res.Message)
	}
	if res.WellID != "34-02" {
		t.Errorf("WellID = %q, want 34-02", res.WellID)
	}
	if got := filepath.Dir(res.TargetPath); got != filepath.Join(wellDir, filepath.FromSlash(wantDir)) {
		t.Errorf("target dir = %q, want %q", got, filepath.Join(wellDir, filepath.FromSlash(wantDir)))
	}
	if !strings.Contains(res.Message, note) {
		t.Errorf("message = %q, want note %q", res.Message, note)
	}
}
