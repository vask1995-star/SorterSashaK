package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	ddRoot100 = "100_Developing Solutions/"
	ddRoot200 = "200_Prepare Resources/"
	ddRoot300 = "300_Mobilize Resourses/"
	ddRoot400 = "400_Perform Services/"
	ddRoot500 = "500_Demobilize Resources/"
	ddRoot600 = "600_Complete Reports/"
	ddRoot700 = "700_Review Performance/"
)

// canonicalWellTree is the authoritative folder layout of a well on disk.
// Every target_subfolder in rules.json must resolve to one of these paths.
var canonicalWellTree = []string{
	ddRoot100 + "01 Business Acquisition/04 Official E-mails/In going",
	ddRoot100 + "02 Design of Service/02 Well Profile/02 Approved Plan",
	ddRoot100 + "02 Design of Service/03 Drilling Program",
	ddRoot100 + "02 Design of Service/04 Anti-Collision report",
	ddRoot100 + "02 Design of Service/07 BHA design",
	ddRoot200 + "01 DD/(1a) CP#2 - Inspection Reports",
	ddRoot200 + "02 MWD/(1a) CP#2 - Inspection Reports",
	ddRoot200 + "02 MWD/(1f) CP#2 - Tool Tests",
	ddRoot300 + "01 Shipping Orders",
	ddRoot300 + "02 EMS/Backload",
	ddRoot300 + "02 EMS/Delivery",
	ddRoot300 + "02 EMS/Interfield",
	ddRoot300 + "03 Tools passports",
	ddRoot400 + "01 DD/01 Morning reports DDR/DDR",
	ddRoot400 + "01 DD/01 Morning reports DDR/MR",
	ddRoot400 + "01 DD/01 Morning reports DDR/Scan",
	ddRoot400 + "01 DD/02 ADI",
	ddRoot400 + "01 DD/03 Survey",
	ddRoot400 + "01 DD/04 Actual BHA",
	ddRoot400 + "01 DD/05 BHA reports",
	ddRoot400 + "01 DD/06 Acts NPT",
	ddRoot400 + "01 DD/06 Survey",
	ddRoot400 + "01 DD/07 Spread Sheet",
	ddRoot400 + "01 DD/08 Bit records",
	ddRoot400 + "01 DD/08 Mob Letters",
	ddRoot400 + "01 DD/09 Bit Reports",
	ddRoot400 + "01 DD/10 Drilling parameters & Slide Sheet",
	ddRoot400 + "01 DD/11 Assets",
	ddRoot400 + "01 DD/12 FAD reports",
	ddRoot400 + "01 DD/13 Fishing diagrams",
	ddRoot400 + "01 DD/16 Cheklist & HMS",
	ddRoot400 + "01 DD/17 MPR - JPR",
	ddRoot400 + "01 DD/17 MPR - JPR/JPR",
	ddRoot400 + "01 DD/17 MPR - JPR/MPR",
	ddRoot400 + "01 DD/17 MPR - JPR/Наработка ВЗД",
	ddRoot400 + "01 DD/19 E-mails",
	ddRoot400 + "02 MWD/01 Morning Reports",
	ddRoot400 + "02 MWD/02 TFO/{run}",
	ddRoot400 + "02 MWD/03 WinPul_Critical velocity calc/{run}",
	ddRoot400 + "02 MWD/04 Tool Test/{run}",
	ddRoot400 + "02 MWD/06 Insite Read_Parametr report",
	ddRoot400 + "02 MWD/08 Reliability Export & Sheet",
	ddRoot400 + "02 MWD/09 Interfield EMS",
	ddRoot400 + "02 MWD/10 Inventory",
	ddRoot400 + "02 MWD/11 RAS",
	ddRoot400 + "02 MWD/12 FAD",
	ddRoot400 + "02 MWD/13 Act",
	ddRoot400 + "02 MWD/14 E-mails/ИГиРГИ",
	ddRoot400 + "02 MWD/14 E-mails/ИГиРГИ/BS",
	ddRoot400 + "02 MWD/14 E-mails/ИГиРГИ/HOR",
	ddRoot400 + "02 MWD/14 E-mails/ИГиРГИ/Pilot",
	ddRoot400 + "02 MWD/14 E-mails/ИГиРГИ/TR",
	ddRoot400 + "02 MWD/14 E-mails/с куста",
	ddRoot400 + "02 MWD/14 E-mails/с куста/BS",
	ddRoot400 + "02 MWD/14 E-mails/с куста/HOR",
	ddRoot400 + "02 MWD/14 E-mails/с куста/Pilot",
	ddRoot400 + "02 MWD/14 E-mails/с куста/TR",
	ddRoot400 + "02 MWD/14 E-mails/СИБИНТЕК",
	ddRoot400 + "02 MWD/15 Other",
	ddRoot400 + "04 HSE/Ежемесячный отчет в области ПБОТОС",
	ddRoot500 + "EMS Backload",
	ddRoot600 + "01 Final Survey",
	ddRoot600 + "02 EOWR/1 - Field data",
	ddRoot600 + "02 EOWR/2 - FINAL REPORT",
	ddRoot700 + "01 Close out failure report/DD FAD",
	ddRoot700 + "01 Close out failure report/MWD FAD",
}

func canonicalSet() map[string]struct{} {
	set := make(map[string]struct{}, len(canonicalWellTree)*2)
	for _, path := range canonicalWellTree {
		set[path] = struct{}{}
		set[strings.TrimSuffix(path, "/{run}")] = struct{}{}
	}
	return set
}

// TestAllRulesMatchCanonicalWellTree guards rules.json against drifting away
// from the folder layout that actually exists in the well tree.
func TestAllRulesMatchCanonicalWellTree(t *testing.T) {
	allowed := canonicalSet()
	rules := loadRulesForTest(t)
	if len(rules.CategoryRules) == 0 {
		t.Fatal("rules.json contains no category rules")
	}

	for _, rule := range rules.CategoryRules {
		if rule.Delete {
			continue
		}
		sub := strings.TrimSpace(rule.TargetSubfolder)
		if _, ok := allowed[sub]; !ok {
			t.Errorf("rule %q: target_subfolder %q is outside the canonical well tree", rule.Name, sub)
		}
		if strings.Contains(sub, "Рейс_") || rule.AppendRunSubfolder != "" {
			t.Errorf("rule %q still relies on append_run_subfolder (%q)", rule.Name, rule.AppendRunSubfolder)
		}
	}
}

// TestAutoNumberCategories covers the three folders that must always number
// their files and resolve {run} directly.
func TestAutoNumberCategories(t *testing.T) {
	rules := loadRulesForTest(t)
	cases := map[string]string{
		"tool_test_01.msg":                     ddRoot400 + "02 MWD/04 Tool Test",
		"TFO-100-report.pdf":                   ddRoot400 + "02 MWD/02 TFO",
		"Winpul-Russkoe25-25-09-TR-Run200.msg": ddRoot400 + "02 MWD/03 WinPul_Critical velocity calc",
	}
	for name, wantSub := range cases {
		sub, _, auto := ClassifyFile(name, rules.CategoryRules)
		if !auto {
			t.Errorf("%s: autoNumber = false, want true", name)
		}
		if !strings.HasPrefix(sub, wantSub) {
			t.Errorf("%s: subfolder = %q, want prefix %q", name, sub, wantSub)
		}
	}
}

func TestEMSRouting(t *testing.T) {
	rules := loadRulesForTest(t)
	cases := map[string]string{
		"EMS_Backload_Русское_25_База НУР_241126.msg": ddRoot300 + "02 EMS/Backload",
		"EMS_Interfield_Русское_25.msg":               ddRoot300 + "02 EMS/Interfield",
		"EMS_Delivery_Русское_25.msg":                 ddRoot300 + "02 EMS/Delivery",
	}
	for name, want := range cases {
		if sub, _, _ := ClassifyFile(name, rules.CategoryRules); sub != want {
			t.Errorf("%s: subfolder = %q, want %q", name, sub, want)
		}
	}
}

func TestAuditChecklistTargetsInCanonicalTree(t *testing.T) {
	allowed := canonicalSet()
	check := func(kind string, specs []auditItemSpec) {
		for _, spec := range specs {
			if _, ok := allowed[spec.Subfolder]; !ok {
				t.Errorf("%s %q: subfolder %q is outside the canonical well tree",
					kind, spec.Label, spec.Subfolder)
			}
		}
	}
	check("run item", auditChecklistItems)
	check("well item", auditWellItems)
}

// TestWinPulDuplicateDetection ensures a file already present in the run
// folder is reported as SKIPPED instead of being re-numbered.
func TestWinPulDuplicateDetection(t *testing.T) {
	d, incoming, runDir := newWinPulTestSetup(t)

	const name = "1 Winpul-Russkoe25-25-09-TR-Run200.msg"
	writeFileForTest(t, runDir, name, "identical payload")
	src := writeFileForTest(t, incoming, name, "identical payload")

	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusSkipped {
		t.Fatalf("status = %q, want %q (%s)", res.Status, statusSkipped, res.Message)
	}
	if pathExists(src) {
		t.Errorf("duplicate source %q must be moved out of incoming", src)
	}
	if !pathExists(filepath.Join(incoming, "_DUPLICATES", name)) {
		t.Errorf("duplicate %q was not parked in _DUPLICATES", name)
	}
}
