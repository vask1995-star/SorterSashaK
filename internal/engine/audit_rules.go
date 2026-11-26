package engine

// auditItemSpec describes one run checklist document and where it should live.
type auditItemSpec struct {
	Key              string
	Label            string
	Ext              string
	Subfolder        string
	Patterns         []string
	RunScoped        bool
	Conditional      bool
	RequiredSections []string
}

// auditChecklistItems is the 17-item field checklist for every run.
var auditChecklistItems = []auditItemSpec{
	{Key: "adi", Label: "ADI", Ext: "adi", Subfolder: "400_Perform Services/01 DD/02 ADI"},
	{Key: "knbk_xlsx", Label: "КНБК", Ext: "xlsx", Subfolder: "400_Perform Services/01 DD/04 Actual BHA",
		Patterns: []string{"кнбк", "bha"}},
	{Key: "knbk_pdf", Label: "КНБК", Ext: "pdf", Subfolder: "400_Perform Services/01 DD/04 Actual BHA",
		Patterns: []string{"кнбк", "bha"}},
	{Key: "bha_report", Label: "BHA Report", Ext: "pdf", Subfolder: "400_Perform Services/01 DD/05 BHA reports",
		Patterns: []string{"bha report", "bha perfomance", "bha performance", "отчет кнбк", "отчёт кнбк"}},
	{Key: "drilling_parameters", Label: "DrillingParameters", Ext: "pdf",
		Subfolder: "400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet",
		Patterns:  []string{"drillingparameters", "drilling parameters", "drilling_parameters", "_dsr", "dsr"}},
	{Key: "performance_report", Label: "Performance report", Ext: "xlsx",
		Subfolder: "400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet",
		Patterns:  []string{"performance report", "perfomance report"}},
	{Key: "slide_rotor", Label: "SlideRotor", Ext: "xlsx",
		Subfolder:        "400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet",
		Patterns:         []string{"sliderotor", "slide rotor", "slide_rotor"},
		RequiredSections: []string{"220.7", "155.6"}},
	{Key: "deviation", Label: "Deviation (+интерполяция 10м)", Ext: "xlsx",
		Subfolder: "400_Perform Services/01 DD/06 Survey",
		Patterns:  []string{"deviation", "интерполяц"}},
	{Key: "fishing", Label: "Fishing", Ext: "pdf", Subfolder: "400_Perform Services/01 DD/13 Fishing diagrams",
		Patterns: []string{"fishing", "ловвильн", "фотофишинг", "фото сборки"}},
	{Key: "dd401", Label: "CL-RUS-BUR-SD-DD401", Ext: "pdf",
		Subfolder: "400_Perform Services/01 DD/16 Cheklist & HMS", RunScoped: true,
		Patterns: []string{"dd401", "cl-rus-bur-sd-dd401"}},
	{Key: "mwd402", Label: "CL-RUS-BUR-SD-MWD402", Ext: "pdf",
		Subfolder: "400_Perform Services/01 DD/16 Cheklist & HMS", RunScoped: true,
		Patterns: []string{"mwd402", "cl-rus-bur-sd-mwd402"}},
	{Key: "jsa_001a", Label: "JSA-RUS-BUR-SD-001A", Ext: "pdf",
		Subfolder: "400_Perform Services/01 DD/16 Cheklist & HMS", RunScoped: true,
		Patterns: []string{"001a", "jsa-rus-bur-sd-001a"}},
	{Key: "jsa_001b", Label: "JSA-RUS-BUR-SD-001B", Ext: "pdf",
		Subfolder: "400_Perform Services/01 DD/16 Cheklist & HMS", RunScoped: true,
		Patterns: []string{"001b", "jsa-rus-bur-sd-001b"}},
	{Key: "jpr", Label: "JPR", Ext: "pdf", Subfolder: "400_Perform Services/01 DD/17 MPR - JPR/JPR",
		Patterns: []string{"jpr", "jar performance"}, Conditional: true},
	{Key: "mpr", Label: "MPR", Ext: "pdf", Subfolder: "400_Perform Services/01 DD/17 MPR - JPR/MPR",
		Patterns: []string{"mpr"}, Conditional: true},
	{Key: "bit_401", Label: "FO-RUS-BUR-SD-401", Ext: "xlsx",
		Subfolder: "400_Perform Services/01 DD/08 Bit records",
		Patterns:  []string{"fo-rus-bur-sd-401"}, Conditional: true},
	{Key: "jsa_003", Label: "JSA-RUS-BUR-SD-003 Radiation", Ext: "pdf",
		Subfolder: "400_Perform Services/01 DD/16 Cheklist & HMS",
		Patterns:  []string{"jsa-rus-bur-sd-003", "radiation"}, Conditional: true},
}

// auditWellItems are checked once per well, outside the run cards.
var auditWellItems = []auditItemSpec{
	{Key: "bit_records", Label: "Bit_Records", Subfolder: "400_Perform Services/01 DD/08 Bit records",
		Patterns: []string{"bit_records", "bit records", "bit record", "fo-rus-bur-sd-401", "разбуриван"}},
	{Key: "eowr", Label: "EOWR", Ext: "doc", Subfolder: "600_Complete Reports/02 EOWR/2 - FINAL REPORT",
		Patterns: []string{"eowr", "end of well", "окончательный отчет"}},
}

// itemRequired reports whether the item is mandatory for the detected section.
func itemRequired(spec auditItemSpec, section string) bool {
	if spec.Conditional {
		return false
	}
	if len(spec.RequiredSections) == 0 {
		return true
	}
	for _, allowed := range spec.RequiredSections {
		if section == allowed {
			return true
		}
	}
	return false
}
