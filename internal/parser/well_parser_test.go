package parser

import "testing"

var testPads = []string{"25", "34", "118", "146", "154", "166", "217"}

func TestExtractPadAndWell(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		wantPad  string
		wantWell string
	}{
		{
			name:     "two wells, earliest wins",
			filename: "EMS_Interfield_Русское_146-03_Русское_34-01_270926.msg",
			wantPad:  "146",
			wantWell: "146-03",
		},
		{
			name:     "well before bare pad with spaces",
			filename: "EMS_Interfield_Русское_166-04 _ Русское_154_270926.msg",
			wantPad:  "166",
			wantWell: "166-04",
		},
		{
			name:     "duplicate pad protection",
			filename: "RE_ Russkoe_118_118-02_Deck Test_EM_DGWD Run 100.msg",
			wantPad:  "118",
			wantWell: "118-02",
		},
		{
			name:     "pad and well with cyrillic tail",
			filename: "RE_ RUSS_217_217-04_BS_RT_MD_1408м.msg",
			wantPad:  "217",
			wantWell: "217-04",
		},
		{
			name:     "bare pad only",
			filename: "RE_ Русское 217_Доступ партии ННБ к ИС КИУСС - Well online.msg",
			wantPad:  "217",
			wantWell: "",
		},
		{
			name:     "simple pad and well",
			filename: "RUSS_34_34-01_PL_RT_MD_1463.msg",
			wantPad:  "34",
			wantWell: "34-01",
		},
		{
			name:     "unknown pad",
			filename: "Unknown_999-01_test_270926.msg",
			wantPad:  "",
			wantWell: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pad, well := ExtractPadAndWell(tt.filename, testPads)
			if pad != tt.wantPad || well != tt.wantWell {
				t.Fatalf("ExtractPadAndWell(%q) = (%q, %q), want (%q, %q)",
					tt.filename, pad, well, tt.wantPad, tt.wantWell)
			}
		})
	}
}

func TestExtractPadAndWellDateSuffixIsNotAWell(t *testing.T) {
	if pad, well := ExtractPadAndWell("Русское 217_Доступ_240926.msg", testPads); pad != "217" || well != "" {
		t.Fatalf("got (%q, %q), want (\"217\", \"\")", pad, well)
	}
	if pad, well := ExtractPadAndWell("Русское 217_240926.msg", testPads); pad != "217" || well != "" {
		t.Fatalf("got (%q, %q), want (\"217\", \"\")", pad, well)
	}
}

func TestExtractPadAndWellEmptyInput(t *testing.T) {
	if pad, well := ExtractPadAndWell("", testPads); pad != "" || well != "" {
		t.Fatalf("got (%q, %q), want empty", pad, well)
	}
	if pad, well := ExtractPadAndWell("Русское 217_217-04.msg", nil); pad != "" || well != "" {
		t.Fatalf("no active pads: got (%q, %q), want empty", pad, well)
	}
}

func TestExtractPadAndWellLetterSuffix(t *testing.T) {
	pads := []string{"1"}
	if pad, well := ExtractPadAndWell("Русское_1-1Б.msg", pads); pad != "1" || well != "1-1Б" {
		t.Fatalf("got (%q, %q), want (\"1\", \"1-1Б\")", pad, well)
	}
}

func TestExtractPadAndWellGluedPrefix(t *testing.T) {
	tests := []struct{ filename, wantPad, wantWell string }{
		{"Форма_Фото сборки_КНБК№5_Русское КП34 Скв34-02_155.6mm_FB_ВЗД_LWD.pdf", "34", "34-02"},
		{"Русское_КП-34_Скв.34-02_АКТ.pdf", "34", "34-02"},
		{"Well34-02_Report.msg", "34", "34-02"},
	}
	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			pad, well := ExtractPadAndWell(tt.filename, testPads)
			if pad != tt.wantPad || well != tt.wantWell {
				t.Fatalf("got (%q, %q), want (%q, %q)", pad, well, tt.wantPad, tt.wantWell)
			}
		})
	}
}

func TestExtractPadAndWellTextMonthSuffixIsNotAWell(t *testing.T) {
	tests := []struct{ filename, wantPad, wantWell string }{
		{"Assets_Русское_25_25.Nov.26.xlsx", "25", ""},
		{"Русское_25_25_ноя.26.xlsx", "25", ""},
		{"Русское_25_25 November 2026.pdf", "25", ""},
		{"RUSS_217_217-04_25_ноя.26.msg", "217", "217-04"},
	}
	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			pad, well := ExtractPadAndWell(tt.filename, testPads)
			if pad != tt.wantPad || well != tt.wantWell {
				t.Fatalf("got (%q, %q), want (%q, %q)", pad, well, tt.wantPad, tt.wantWell)
			}
		})
	}
}

func TestExtractPadAndWellRejectsRepeatedPadAsWell(t *testing.T) {
	for _, filename := range []string{
		"Русское_25-25.pdf",
		"Русское_25_25.Nov.26.xlsx",
		"Русское_25 25.11.26.xlsx",
		"Русское_118_118.pdf",
		"Русское_34-34.msg",
	} {
		if pad, well := ExtractPadAndWell(filename, testPads); well != "" {
			t.Errorf("%q: well = %q, want empty (pad %q)", filename, well, pad)
		}
	}
	pad, well := ExtractPadAndWell("RE_ Russkoe_118_118-02_Deck Test Run 100.msg", testPads)
	if pad != "118" || well != "118-02" {
		t.Fatalf("third segment: got (%q, %q), want (\"118\", \"118-02\")", pad, well)
	}
}

func TestExtractPadAndWellAdjacentPadAndWell(t *testing.T) {
	tests := []struct{ filename, wantPad, wantWell string }{
		{"Assets_34_34-02_26.Nov.26.xlsx", "34", "34-02"},
		{"_SRFC_3_ТНГ_РУСС_34_34-02_25_11_2026.msg", "34", "34-02"},
		{"2026.11.25_Русское_КП-34_скв.34-02_Суточный рапорт ННБ.xlsm", "34", "34-02"},
		{"Русское_34_34-02_25.11.2026.xlsx", "34", "34-02"},
	}
	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			pad, well := ExtractPadAndWell(tt.filename, testPads)
			if pad != tt.wantPad || well != tt.wantWell {
				t.Fatalf("got (%q, %q), want (%q, %q)", pad, well, tt.wantPad, tt.wantWell)
			}
		})
	}
}

func TestExtractPadAndWellLeadingDateIsNotAPad(t *testing.T) {
	const name = "2026.11.25_Русское_КП-131_Скв.131-02 Акт АВР по ННБ.xlsx"
	if pad, well := ExtractPadAndWell(name, []string{"25"}); pad != "" || well != "" {
		t.Fatalf("25 only: got (%q, %q), want empty (date 25 must not be a pad)", pad, well)
	}
	if pad, well := ExtractPadAndWell(name, []string{"25", "131"}); pad != "131" || well != "131-02" {
		t.Fatalf("131 enabled: got (%q, %q), want (\"131\", \"131-02\")", pad, well)
	}
}

func TestExtractPadAndWellTrailingYearDateIsNotAPad(t *testing.T) {
	const name = "Русское_КП-131_Скв.131-02_Акт АВР_2026.11.25.xlsx"
	if pad, well := ExtractPadAndWell(name, []string{"25"}); pad != "" || well != "" {
		t.Fatalf("got (%q, %q), want empty", pad, well)
	}
}

func TestExtractRun(t *testing.T) {
	tests := []struct {
		filename string
		want     string
	}{
		{"RE_ Russkoe_118_118-02_Deck Test_EM_DGWD Run 100.msg", "100"},
		{"RE_ Russkoe_118_Run 200.msg", "200"},
		{"RE_ Russkoe_118_Run_250.msg", "250"},
		{"RE_ Russkoe_118_рейс 71.msg", "71"},
		{"Русское 217_Рейс-1088.msg", "1088"},
		{"RE_ Русское_217-04_КНБК № 12.msg", "12"},
		{"RE_ Русское_217-04_BHA-7.msg", "7"},
		{"RE_ RUSS_217_217-04_BS_RT_MD_1408м.msg", ""},
		{"RUSS_34_34-01_PL_RT_MD_1463.msg", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			if got := ExtractRun(tt.filename); got != tt.want {
				t.Fatalf("ExtractRun(%q) = %q, want %q", tt.filename, got, tt.want)
			}
		})
	}
}
