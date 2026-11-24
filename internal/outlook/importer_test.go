package outlook_test

import (
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/config"
	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/outlook"
)

func loadRealRules(t *testing.T) *models.RulesConfig {
	t.Helper()
	rules, err := config.LoadRules(filepath.Join("..", "..", "rules.json"))
	if err != nil {
		t.Fatalf("load rules.json: %v", err)
	}
	if len(rules.CategoryRules) == 0 || len(rules.ActivePads) == 0 {
		t.Fatal("rules.json must define active_pads and category_rules")
	}
	return rules
}

func TestShouldImportEmail(t *testing.T) {
	rules := loadRealRules(t)

	cases := []struct {
		name        string
		subject     string
		attachments []string
		wantMatched bool
		wantPad     string
	}{
		{
			name:        "rule match in subject",
			subject:     "RE_ Russkoe_118_118-02_Deck Test_EM_DGWD Run 100",
			wantMatched: true,
			wantPad:     "118",
		},
		{
			name:        "pad chatter stays in outlook",
			subject:     "Куст 146: коллеги, подскажите когда завоз переводников?",
			wantMatched: false,
			wantPad:     "146",
		},
		{
			name:        "rule match via attachment",
			subject:     "Пересылаю скан",
			attachments: []string{"RUSS_217_217-04_BS_RT_MD_1408м.pdf"},
			wantMatched: true,
			wantPad:     "217",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			matched, pad, well, category := outlook.ShouldImportEmail(tc.subject, tc.attachments, rules)
			if matched != tc.wantMatched {
				t.Fatalf("matched = %v, want %v (pad=%q well=%q category=%q)", matched, tc.wantMatched, pad, well, category)
			}
			if pad != tc.wantPad {
				t.Fatalf("pad = %q, want %q", pad, tc.wantPad)
			}
			if matched && category == "" {
				t.Fatal("matched email must carry a category")
			}
			if !matched && category != "" {
				t.Fatalf("unmatched email must not carry a category, got %q", category)
			}
		})
	}
}

func TestShouldImportEmailWithoutPad(t *testing.T) {
	rules := loadRealRules(t)
	matched, pad, well, category := outlook.ShouldImportEmail("Совещание в 15:00", nil, rules)
	if matched || pad != "" || well != "" || category != "" {
		t.Fatalf("unrelated email must be ignored, got matched=%v pad=%q well=%q category=%q", matched, pad, well, category)
	}
}
