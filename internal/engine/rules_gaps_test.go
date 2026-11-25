package engine

import "testing"

// TestClassifyRegressionGaps locks the routing of real files that used to fall
// into _UNRESOLVED/UNCLASSIFIED_RULES or the wrong category folder.
func TestClassifyRegressionGaps(t *testing.T) {
	rules := loadRulesForTest(t)
	cases := map[string]string{
		"34-02-500 BHA Perfomance.pdf":                     ddBase + "/05 BHA reports",
		"34-02-500 Jar Performance #11118038.pdf":          ddBase + "/17 MPR - JPR/JPR",
		"Russkoe 34-02 EOWR.doc":                           "600_Complete Reports/02 EOWR/2 - FINAL REPORT",
		"Russkoe 34-02-500 Фотофишинг_155.6mm_ВЗД_LWD.pdf": ddBase + "/13 Fishing diagrams",
		"Fishing_34_34-02_КНБК №4_155.6 .xlsx.xlsm":        ddBase + "/13 Fishing diagrams",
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
