package config

import (
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestLoadRulesRejectsUnsafePaths(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{"traversal", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"../outside","keywords":["k"]}]}`},
		{"absolute", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"C:/Windows/Temp","keywords":["k"]}]}`},
		{"unc", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"//server/share","keywords":["k"]}]}`},
		{"drive_colon", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"C:evil","keywords":["k"]}]}`},
		{"ads", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"docs/file.txt:stream","keywords":["k"]}]}`},
		{"reserved", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"docs/CON.txt","keywords":["k"]}]}`},
		{"append_traversal", `{"active_pads":["25"],"category_rules":[{"name":"bad","target_subfolder":"docs","append_run_subfolder":"../../evil","keywords":["k"]}]}`},
		{"bad_pad", `{"active_pads":["../25"],"category_rules":[]}`},
		{"reserved_pad", `{"active_pads":["nul"],"category_rules":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rules.json")
			if err := os.WriteFile(path, []byte(tc.json), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadRules(path); err == nil {
				t.Fatalf("LoadRules(%s) succeeded, want error", tc.name)
			}
		})
	}
}

func TestSaveRulesAndPadsRejectsUnsafeConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	valid := &models.RulesConfig{
		ActivePads: []string{"25", "166"},
		CategoryRules: []models.CategoryRule{{
			Name:            "TFO",
			TargetSubfolder: "400_Perform Services/02 MWD/02 TFO/{run}",
			Keywords:        []string{"tfo"},
		}},
	}
	if err := SaveRules(path, valid); err != nil {
		t.Fatalf("SaveRules valid: %v", err)
	}
	if err := SaveActivePads(path, []string{"25", "CON"}); err == nil {
		t.Fatal("SaveActivePads accepted reserved pad CON")
	}
	loaded, err := LoadRules(path)
	if err != nil {
		t.Fatalf("LoadRules: %v", err)
	}
	if len(loaded.ActivePads) != 2 || loaded.ActivePads[1] != "166" {
		t.Fatalf("valid rules overwritten on failed SaveActivePads: %+v", loaded.ActivePads)
	}
}

func TestAppSettingsValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := SaveAppSettings(path, &models.AppSettings{
		BaseWellsRoot:   `C:\Wells\Root`,
		LastIncomingDir: `C:\Incoming`,
	}); err != nil {
		t.Fatalf("SaveAppSettings valid: %v", err)
	}
	for _, bad := range []models.AppSettings{
		{BaseWellsRoot: `\\evil\share`},
		{BaseWellsRoot: `C:\Wells\..\Outside`},
		{BaseWellsRoot: `C:\Wells\dir:ads`},
		{BaseWellsRoot: `C:\Wells`, LastIncomingDir: `\\server\incoming`},
	} {
		if err := SaveAppSettings(path, &bad); err == nil {
			t.Fatalf("SaveAppSettings accepted unsafe settings: %+v", bad)
		}
	}
}
