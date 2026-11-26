package engine

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

const mrBase = "400_Perform Services/01 DD/01 Morning reports DDR/MR"

func newWellSetup(t *testing.T, dirNames ...string) (*Dispatcher, string, string) {
	t.Helper()
	root := t.TempDir()
	wellsRoot, incoming := filepath.Join(root, "wells"), filepath.Join(root, "incoming")
	for _, name := range dirNames {
		if err := os.MkdirAll(filepath.Join(wellsRoot, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := NewDispatcher(loadRulesForTest(t))
	if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}
	return d, wellsRoot, incoming
}

// TestOverwriteRuleReplacesExistingFile covers "Реализация ПКМ ГУД": duplicate
// checks are skipped and an already-filed MR is replaced instead of copied.
func TestOverwriteRuleReplacesExistingFile(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 166-07")
	const name = "Реализация ПКМ ГУД_Русское_КП-166_скв.166-07.xlsx"
	wellDir := filepath.Join(wellsRoot, "Well 166-07")
	destDir := filepath.Join(wellDir, filepath.FromSlash(mrBase))
	destPath := filepath.Join(destDir, name)
	writeFileForTest(t, destDir, name, "old payload")
	src := writeFileForTest(t, incoming, name, "new payload")

	dry := d.ProcessFile(src, incoming, true)
	if dry.Status != statusDryRun || !strings.Contains(dry.Message, "[ЗАМЕНА СУЩЕСТВУЮЩЕГО]") {
		t.Fatalf("dry-run = %q / %q", dry.Status, dry.Message)
	}
	if dry.TargetPath != destPath {
		t.Errorf("target = %q, want %q", dry.TargetPath, destPath)
	}

	live := d.ProcessFile(src, incoming, false)
	if live.Status != statusMoved || !strings.Contains(live.Message, "[ЗАМЕНЁН]") {
		t.Fatalf("live = %q / %q", live.Status, live.Message)
	}
	if got := readContent(t, destPath); got != "new payload" {
		t.Errorf("dest content = %q, want new payload", got)
	}
}

// TestEOWRRuleOverwritesFinalReport replaces a revised final well report.
func TestEOWRRuleOverwritesFinalReport(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	const name, sub = "Russkoe 154-05 EOWR.doc", "600_Complete Reports/02 EOWR/2 - FINAL REPORT"
	destDir := filepath.Join(wellsRoot, "Well 154-05", filepath.FromSlash(sub))
	writeFileForTest(t, destDir, name, "old report")
	src := writeFileForTest(t, incoming, name, "new report")
	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusMoved || !strings.Contains(res.Message, "[ЗАМЕНЁН]") {
		t.Fatalf("live = %q / %q", res.Status, res.Message)
	}
	if want := filepath.Join(destDir, name); res.TargetPath != want {
		t.Errorf("target = %q, want %q", res.TargetPath, want)
	}
	if got := readContent(t, filepath.Join(destDir, name)); got != "new report" {
		t.Errorf("dest content = %q, want new report", got)
	}
}

// TestCLRusTFOAndSRNNBRouting locks CL-RUS TFO run buckets and СР_ННБ DDR files.
func TestCLRusTFOAndSRNNBRouting(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 146-06", "Well 166-07Б")
	cases := []struct {
		name, wellDir, wantSub string
	}{
		{
			name:    "1 CL-RUS-BUR-ROC-400-Russkoe-146-146-06-Run100.msg",
			wellDir: "Well 146-06",
			wantSub: "400_Perform Services/02 MWD/02 TFO/100",
		},
		{
			name:    "2026.11.25_Русское_КП-166_скв.166-07Б_СР_ННБ.xlsx",
			wellDir: "Well 166-07Б",
			wantSub: "400_Perform Services/01 DD/01 Morning reports DDR/DDR",
		},
	}
	for _, tc := range cases {
		res := d.ProcessFile(writeFileForTest(t, incoming, tc.name, "payload"), incoming, true)
		wantDir := filepath.Join(wellsRoot, tc.wellDir, filepath.FromSlash(tc.wantSub))
		if got := filepath.Dir(res.TargetPath); got != wantDir {
			t.Errorf("%s: dir = %q, want %q", tc.name, got, wantDir)
		}
		if base := filepath.Base(res.TargetPath); base != tc.name {
			t.Errorf("%s: name = %q, want unchanged", tc.name, base)
		}
	}
}

// TestSRFCXlsmAndAdjacentPadRouting locks the 34_34-02 parsing fix together
// with the _SRFC_ rule and the .xlsm extension of the DDR rule.
func TestSRFCXlsmAndAdjacentPadRouting(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 34-02")
	cases := map[string]string{
		"Assets_34_34-02_26.Nov.26.xlsx":                              "400_Perform Services/01 DD/11 Assets",
		"_SRFC_3_ТНГ_РУСС_34_34-02_25_11_2026.msg":                    "300_Mobilize Resourses/02 EMS/Delivery",
		"2026.11.25_Русское_КП-34_скв.34-02_Суточный рапорт ННБ.xlsm": "400_Perform Services/01 DD/01 Morning reports DDR/DDR",
	}
	for name, sub := range cases {
		res := d.ProcessFile(writeFileForTest(t, incoming, name, "payload"), incoming, true)
		want := filepath.Join(wellsRoot, "Well 34-02", filepath.FromSlash(sub), name)
		if res.TargetPath != want {
			t.Errorf("%s: target = %q, want %q (%s)", name, res.TargetPath, want, res.Message)
		}
	}
}

// TestXLSXContentFallbackRoutesPKM recovers the well from workbook text when
// the name carries none.
func TestXLSXContentFallbackRoutesPKM(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 131-02")
	d.Rules.ActivePads = append(d.Rules.ActivePads, "131")
	const name = "Реализация ПКМ ГУД_БурСервис.xlsx"
	src := writeZipForTest(t, incoming, name, map[string]string{
		"xl/sharedStrings.xml": `<sst><si><t>Скв. 131-02</t></si></sst>`,
	})
	res := d.ProcessFile(src, incoming, true)
	want := filepath.Join(wellsRoot, "Well 131-02", filepath.FromSlash(mrBase))
	if got := filepath.Dir(res.TargetPath); got != want {
		t.Fatalf("dir = %q, want %q (%s)", got, want, res.Message)
	}
}

// TestMSGContentFallbackRoutesDeckTest recovers the well from UTF-16LE text.
func TestMSGContentFallbackRoutesDeckTest(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 131-02")
	d.Rules.ActivePads = append(d.Rules.ActivePads, "131")
	const name = "1 DeckTest DGWD Run 600.msg"
	src := writeRawFileForTest(t, incoming, name, append([]byte("header "), utf16LE("Well 131-02")...))
	res := d.ProcessFile(src, incoming, true)
	want := filepath.Join(wellsRoot, "Well 131-02",
		filepath.FromSlash("400_Perform Services/02 MWD/04 Tool Test/600"))
	if got := filepath.Dir(res.TargetPath); got != want {
		t.Fatalf("dir = %q, want %q (%s)", got, want, res.Message)
	}
}

func writeZipForTest(t *testing.T, dir, name string, entries map[string]string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zw := zip.NewWriter(file)
	for entry, content := range entries {
		w, err := zw.Create(entry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeRawFileForTest(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func utf16LE(text string) []byte {
	units := utf16.Encode([]rune(text))
	buf := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		buf = append(buf, byte(unit), byte(unit>>8))
	}
	return buf
}

// TestParamReportVibrationRoutesToInsite keeps ParamReport mail out of E-mails.
func TestParamReportVibrationRoutesToInsite(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	const wantSub = "400_Perform Services/02 MWD/06 Insite Read_Parametr report"
	for _, name := range []string{
		"1 Русское154_154-05_ParamReport&Vibration_Run500.msg",
		"2 RE_ Русское154_154-05_ParamReport&Vibration_Run500.msg",
	} {
		res := d.ProcessFile(writeFileForTest(t, incoming, name, "payload"), incoming, true)
		want := filepath.Join(wellsRoot, "Well 154-05", filepath.FromSlash(wantSub), name)
		if res.TargetPath != want {
			t.Errorf("%s: target = %q, want %q (%s)", name, res.TargetPath, want, res.Message)
		}
	}
}

func readContent(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// TestWellSuffixFallback routes "166-07" files to the newest suffixed well.
func TestWellSuffixFallback(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t,
		"000001-Well 166-07А", "000002-Well 166-07Б")
	best := filepath.Join(wellsRoot, "000002-Well 166-07Б")
	cases := map[string]string{
		"4 RE_ TFO 166 well 166-07 Run 200 (TR).msg":                  "400_Perform Services/02 MWD/02 TFO/200",
		"TNG-RUS-166-07-Performance report-220.7-Run 200-MD 677.xlsx": "400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet",
	}
	for name, sub := range cases {
		res := d.ProcessFile(writeFileForTest(t, incoming, name, "payload"), incoming, true)
		if want := filepath.Join(best, filepath.FromSlash(sub)); filepath.Dir(res.TargetPath) != want {
			t.Errorf("%s: dir = %q, want %q", name, filepath.Dir(res.TargetPath), want)
		}
		if !strings.Contains(res.Message, "[Скв 166-07 -> 166-07Б]") {
			t.Errorf("%s: message = %q, want suffix note", name, res.Message)
		}
	}
}
