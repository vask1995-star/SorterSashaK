package engine

import (
	"testing"
)

// TestClassifyRegressionGaps locks the routing of real files that used to fall
// into _UNRESOLVED/UNCLASSIFIED_RULES.
func TestClassifyRegressionGaps(t *testing.T) {
	rules := loadRulesForTest(t)
	cases := map[string]string{
		"34-02-500 BHA Perfomance.pdf":                                  ddBase + "/05 BHA reports",
		"TNG-RUS-34-02-1-Performance report-155.6-Run 500-MD 2020.xlsx": ddBase + "/05 BHA reports",
		"34-02-500 Jar Performance #11118038.pdf":                       ddBase + "/17 MPR - JPR/JPR",
		"Russkoe 34-02 EOWR.doc":                                        "600_Complete Reports/02 EOWR/2 - FINAL REPORT",
		"Russkoe 34-02-500 Фотофишинг_155.6mm_ВЗД_LWD.pdf":              ddBase + "/13 Fishing diagrams",
		"Fishing_34_34-02_КНБК №4_155.6 .xlsx.xlsm":                     ddBase + "/13 Fishing diagrams",
		"Russkoe_Pad 34_Well 34-02_Reliability Data Sheet.xls":          mwdBase + "/08 Reliability Export & Sheet",
		"Русское_КП-34_скв.34-02_Секция 155.6мм АКТ о наличии оборудования.pdf": ddBase + "/11 Assets",
		"Форма_Фото сборки_КНБК№5_Русское КП34 Скв34-02_155.6mm_FB_ВЗД_LWD.pdf": ddBase + "/05 BHA reports",
	}

	for name, want := range cases {
		if sub, _, _ := ClassifyFile(name, rules.CategoryRules); sub != want {
			t.Errorf("%s: subfolder = %q, want %q", name, sub, want)
		}
	}
}

// TestClassifyUnknownEntityStillClassified guards the motor-hours report: it
// carries no pad or well, so it must be classified but left for manual filing.
func TestClassifyUnknownEntityStillClassified(t *testing.T) {
	rules := loadRulesForTest(t)
	const name = "Наработка ДР3-120 №250-100012241_.pdf"
	if sub, _, _ := ClassifyFile(name, rules.CategoryRules); sub == "_UNCLASSIFIED" {
		t.Fatalf("%s: still unclassified", name)
	}
}
