package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ddBase     = "400_Perform Services/01 DD"
	ddMornings = ddBase + "/01 Morning reports DDR"
)

// TestRuleRoutingRegressions locks the routing of real-world DDR, АВР and
// Assets names, including the "25_25.Nov.26" date suffix that must not become
// well 25-25.
func TestRuleRoutingRegressions(t *testing.T) {
	root := t.TempDir()
	wellsRoot := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	for _, dir := range []string{"Well 25-09", "Well 25-10Б"} {
		if err := os.MkdirAll(filepath.Join(wellsRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}

	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}

	cases := []struct {
		name    string
		wantDir string
		wantID  string
	}{
		{
			name:    "Assets_Русское_25_25.Nov.26.xlsx",
			wantDir: ddBase + "/11 Assets",
			wantID:  "Куст 25 -> Последняя скв",
		},
		{
			name:    "2026.11.22_Русское_КП-25_Скв.25-10Б Акт АВР по ННБ.pdf",
			wantDir: ddBase + "/07 Spread Sheet",
			wantID:  "25-10Б",
		},
		{
			name:    "2026.11.24_Русское_КП-25_скв_25-09 Акт АВР по ННБ.xlsx",
			wantDir: ddBase + "/07 Spread Sheet",
			wantID:  "25-09",
		},
		{
			name:    "2026.11.24_Русское_КП-25_скв_25-09_Суточный рапорт ННБ.xlsx",
			wantDir: ddMornings + "/DDR",
			wantID:  "25-09",
		},
		{
			name:    "Russkoe 25-09 Суточный рапорт ННБ_24.11.2026.pdf",
			wantDir: ddMornings + "/Scan",
			wantID:  "25-09",
		},
		{
			name:    "3.1 Morning report_Pad_25_Well_25-09 Russkoe_25.11.26.xlsx",
			wantDir: ddMornings + "/MR",
			wantID:  "25-09",
		},
	}

	for _, c := range cases {
		writeFileForTest(t, incoming, c.name, c.name)
	}

	byName := make(map[string]string, len(cases))
	for _, res := range d.ProcessBatch(incoming, false, nil) {
		byName[res.FileName] = res.Status + "\x00" + res.WellID + "\x00" + res.TargetPath
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, ok := byName[c.name]
			if !ok {
				t.Fatalf("file was not processed")
			}
			parts := strings.SplitN(raw, "\x00", 3)
			status, wellID, target := parts[0], parts[1], parts[2]
			if status != statusMoved {
				t.Fatalf("status = %q, want %q", status, statusMoved)
			}
			if wellID != c.wantID {
				t.Errorf("WellID = %q, want %q", wellID, c.wantID)
			}
			if !pathExists(target) {
				t.Errorf("target %q does not exist", target)
			}
			gotDir := filepath.ToSlash(filepath.Dir(target))
			if want := "/" + c.wantDir; !strings.HasSuffix(gotDir, want) {
				t.Errorf("target dir = %q, want suffix %q", gotDir, want)
			}
			if base := filepath.Base(target); base != c.name {
				t.Errorf("target base = %q, want %q", base, c.name)
			}
		})
	}
}

// TestWinPulRunSubfolderRouting locks WinPul dispatch into the {run} subfolder
// and the plain-WinPul fallback when the run number is absent.
func TestWinPulRunSubfolderRouting(t *testing.T) {
	root := t.TempDir()
	wellsRoot := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	if err := os.MkdirAll(filepath.Join(wellsRoot, "Well 25-09"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}

	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}

	cases := []struct {
		name     string
		wantDir  string
		wantBase string
	}{
		{
			name:     "1 Winpul-Russkoe25-25-09-TR-Run200.msg",
			wantDir:  "400_Perform Services/WinPul/200",
			wantBase: "1_Winpul-Russkoe25-25-09-TR-Run200.msg",
		},
		{
			name:     "Winpul-Russkoe25-25-09-report.msg",
			wantDir:  "400_Perform Services/WinPul",
			wantBase: "1_Winpul-Russkoe25-25-09-report.msg",
		},
	}

	for _, c := range cases {
		src := writeFileForTest(t, incoming, c.name, c.name)
		res := d.ProcessFile(src, incoming, false)
		t.Run(c.name, func(t *testing.T) {
			if res.Status != statusMoved {
				t.Fatalf("status = %q, message = %q, want %q", res.Status, res.Message, statusMoved)
			}
			gotDir := filepath.ToSlash(filepath.Dir(res.TargetPath))
			if want := "/" + c.wantDir; !strings.HasSuffix(gotDir, want) {
				t.Errorf("target dir = %q, want suffix %q", gotDir, want)
			}
			if strings.Contains(gotDir, "{run}") {
				t.Errorf("target dir = %q, still contains {run}", gotDir)
			}
			if base := filepath.Base(res.TargetPath); base != c.wantBase {
				t.Errorf("target base = %q, want %q", base, c.wantBase)
			}
			if !pathExists(res.TargetPath) {
				t.Errorf("target %q does not exist", res.TargetPath)
			}
		})
	}

	runDir := filepath.Join(wellsRoot, "Well 25-09", "400_Perform Services", "WinPul", "200")
	if !isDirectory(runDir) {
		t.Errorf("run directory %q was not created", runDir)
	}
}
