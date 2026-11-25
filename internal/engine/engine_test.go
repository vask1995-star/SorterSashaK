package engine

import (
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestFindDuplicateInDir(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	destDir := filepath.Join(root, "dest")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatalf("mkdir dest: %v", err)
	}

	src := writeTempFile(t, srcDir, "incoming.msg", "identical payload")
	writeTempFile(t, destDir, "stored.msg", "identical payload")

	isDup, name, err := FindDuplicateInDir(src, destDir)
	if err != nil {
		t.Fatalf("FindDuplicateInDir: %v", err)
	}
	if !isDup || name != "stored.msg" {
		t.Fatalf("got isDup=%v name=%q, want true and stored.msg", isDup, name)
	}

	if isDup, name, err = FindDuplicateInDir(src, filepath.Join(root, "missing")); err != nil || isDup || name != "" {
		t.Fatalf("missing dir: got isDup=%v name=%q err=%v", isDup, name, err)
	}

	other := writeTempFile(t, srcDir, "other.msg", "different payload")
	if isDup, name, err = FindDuplicateInDir(other, destDir); err != nil || isDup || name != "" {
		t.Fatalf("different content: got isDup=%v name=%q err=%v", isDup, name, err)
	}
}

func TestResolveTargetFilenameAutoNumber(t *testing.T) {
	root := t.TempDir()

	empty := filepath.Join(root, "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatalf("mkdir empty: %v", err)
	}
	if got, want := ResolveTargetFilename("test.msg", empty, true), filepath.Join(empty, "1_test.msg"); got != want {
		t.Fatalf("empty dir: got %q, want %q", got, want)
	}

	numbered := filepath.Join(root, "numbered")
	if err := os.MkdirAll(numbered, 0o755); err != nil {
		t.Fatalf("mkdir numbered: %v", err)
	}
	writeTempFile(t, numbered, "1_a.msg", "a")

	if got, want := ResolveTargetFilename("test.msg", numbered, true), filepath.Join(numbered, "2_test.msg"); got != want {
		t.Fatalf("next sequence: got %q, want %q", got, want)
	}
	if got, want := ResolveTargetFilename("1_test.msg", numbered, true), filepath.Join(numbered, "1_test.msg"); got != want {
		t.Fatalf("preserve prefix: got %q, want %q", got, want)
	}
	if got, want := ResolveTargetFilename("1 test.msg", numbered, true), filepath.Join(numbered, "1 test.msg"); got != want {
		t.Fatalf("preserve space prefix: got %q, want %q", got, want)
	}
	if got, want := ResolveTargetFilename("1-test.msg", numbered, true), filepath.Join(numbered, "1-test.msg"); got != want {
		t.Fatalf("preserve hyphen prefix: got %q, want %q", got, want)
	}
}

func TestResolveTargetFilenameCopySuffix(t *testing.T) {
	destDir := t.TempDir()
	writeTempFile(t, destDir, "report.msg", "first")
	writeTempFile(t, destDir, "report_copy1.msg", "second")

	got := ResolveTargetFilename("report.msg", destDir, false)
	want := filepath.Join(destDir, "report_copy2.msg")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestClassifyFile(t *testing.T) {
	rules := []models.CategoryRule{
		{Name: "HOR", TargetSubfolder: "ИГиРГИ/HOR", Keywords: []string{"(ос)"}, Extensions: []string{"msg", "pdf"}},
		{Name: "ИГиРГИ BS", TargetSubfolder: "ИГиРГИ/BS", Keywords: []string{"игирги", "bs"}, Extensions: []string{"msg", "pdf"}},
		{Name: "с куста BS", TargetSubfolder: "с куста/BS", Keywords: []string{"с куста"}, Extensions: []string{"msg"}},
		{Name: "СИБИНТЕК", TargetSubfolder: "СИБИНТЕК", Keywords: []string{"сибинтек"}, AutoNumber: true},
		{
			Name:               "Tool Test",
			TargetSubfolder:    "400_Perform Services/02 MWD/04 Tool Test",
			AppendRunSubfolder: "{run}",
			Keywords:           []string{"tool test"},
			AutoNumber:         true,
		},
	}

	cases := []struct {
		name       string
		filename   string
		wantSub    string
		wantRun    string
		wantAutoNo bool
	}{
		{"hor", "ИГиРГИ куст 12 (ос) run 100.msg", "ИГиРГИ/HOR", "100", false},
		{"igirgi bs", "ИГиРГИ сводка run 12.msg", "ИГиРГИ/BS", "12", false},
		{"s kusta", "Отчёт с куста run 70.msg", "с куста/BS", "70", false},
		{"sibintek", "СИБИНТЕК акт.pdf", "СИБИНТЕК", "", true},
		{"tool test", "400 Perform Services 02 MWD 04 Tool Test run 100.msg", "400_Perform Services/02 MWD/04 Tool Test/100", "100", true},
		{"unclassified", "unknown.xlsx", "_UNCLASSIFIED", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sub, run, autoNo := ClassifyFile(tc.filename, rules)
			if sub != tc.wantSub || run != tc.wantRun || autoNo != tc.wantAutoNo {
				t.Fatalf("got (%q, %q, %v), want (%q, %q, %v)",
					sub, run, autoNo, tc.wantSub, tc.wantRun, tc.wantAutoNo)
			}
		})
	}
}

func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}
