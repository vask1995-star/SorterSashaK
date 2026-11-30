package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"drilling-dispatcher/internal/models"
)

type fakeSymlinkInfo struct{}

func (fakeSymlinkInfo) Name() string       { return "link" }
func (fakeSymlinkInfo) Size() int64        { return 0 }
func (fakeSymlinkInfo) Mode() os.FileMode  { return os.ModeSymlink | 0o777 }
func (fakeSymlinkInfo) ModTime() time.Time { return time.Time{} }
func (fakeSymlinkInfo) IsDir() bool        { return false }
func (fakeSymlinkInfo) Sys() any           { return nil }

func TestIsReparseOrSymlinkDetectsModeSymlink(t *testing.T) {
	reparse, err := isReparseOrSymlink("link", fakeSymlinkInfo{})
	if err != nil || !reparse {
		t.Fatalf("isReparseOrSymlink(ModeSymlink) = (%v, %v), want (true, nil)", reparse, err)
	}
}

func TestValidatePathWithinRootBlocksUnsafeTargets(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name   string
		target string
	}{
		{"parent_traversal", filepath.Join(root, "..", "outside", "file.txt")},
		{"nested_traversal", filepath.Join(root, "well", "..", "..", "outside.txt")},
		{"absolute_outside", filepath.Join(t.TempDir(), "other.txt")},
		{"unc_path", `\\server\share\file.txt`},
		{"device_path", `\\?\C:\Temp\file.txt`},
		{"drive_relative", `C:evil.txt`},
		{"drive_only", `C:`},
		{"ads_stream", filepath.Join(root, "doc.txt:hidden")},
		{"reserved_con", filepath.Join(root, "CON")},
		{"reserved_nul_ext", filepath.Join(root, "sub", "nul.pdf")},
		{"reserved_com1_dot", filepath.Join(root, "com1.")},
		{"trailing_space", filepath.Join(root, "bad ")},
		{"trailing_dot", filepath.Join(root, "bad.")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidatePathWithinRoot(root, tc.target, false); err == nil {
				t.Fatalf("ValidatePathWithinRoot(%q) succeeded, want error", tc.target)
			}
		})
	}

	valid := filepath.Join(root, "Well 25-09", "400_Perform Services", "01 DD", "report.pdf")
	if _, err := ValidatePathWithinRoot(root, valid, false); err != nil {
		t.Fatalf("valid path rejected: %v", err)
	}
}

func TestDispatcherBlocksPathTraversalRulesAndKeepsSource(t *testing.T) {
	cases := []struct {
		name      string
		subfolder string
	}{
		{"traversal", "../escape"},
		{"absolute", `C:\Temp\escape`},
		{"unc", `//server/share/escape`},
		{"drive_relative", `C:escape`},
		{"ads", `docs/file:ads`},
		{"reserved", `docs/NUL`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			wellsRoot := filepath.Join(root, "wells")
			incoming := filepath.Join(root, "incoming")
			if err := os.MkdirAll(filepath.Join(wellsRoot, "Well 25-09"), 0o755); err != nil {
				t.Fatal(err)
			}
			rules := &models.RulesConfig{
				ActivePads: []string{"25"},
				CategoryRules: []models.CategoryRule{{
					Name:            "Unsafe",
					TargetSubfolder: tc.subfolder,
					Keywords:        []string{"report"},
					Extensions:      []string{"txt"},
				}},
			}
			d := NewDispatcher(rules)
			if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
				t.Fatal(err)
			}
			src := writeFileForTest(t, incoming, "25-09_report.txt", "keep me safe")
			res := d.ProcessFile(src, incoming, false)
			if res.Status != statusError {
				t.Fatalf("status = %q, want %q (target=%q msg=%q)", res.Status, statusError, res.TargetPath, res.Message)
			}
			if got := readContent(t, src); got != "keep me safe" {
				t.Fatalf("source damaged or lost: %q", got)
			}
		})
	}
}
