//go:build windows

package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestPathGuardBlocksWindowsJunction(t *testing.T) {
	root := t.TempDir()
	wellsRoot := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	outside := filepath.Join(root, "outside")
	wellDir := filepath.Join(wellsRoot, "Well 25-09")
	if err := os.MkdirAll(wellDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	junction := filepath.Join(wellDir, "Документы")
	cmd := exec.Command("cmd", "/c", "mklink", "/J", junction, outside)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
	}

	rules := &models.RulesConfig{
		ActivePads: []string{"25"},
		CategoryRules: []models.CategoryRule{{
			Name:            "Docs",
			TargetSubfolder: "Документы",
			Keywords:        []string{"report"},
			Extensions:      []string{"txt"},
		}},
	}
	d := NewDispatcher(rules)
	if _, _, err := d.DiscoverWells(wellsRoot); err != nil {
		t.Fatal(err)
	}

	src := writeFileForTest(t, incoming, "25-09_report.txt", "do not escape")
	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusError {
		t.Fatalf("junction target allowed: status=%q msg=%q", res.Status, res.Message)
	}
	if got := readContent(t, src); got != "do not escape" {
		t.Fatalf("source lost: %q", got)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("file escaped through junction into %s: %v (err=%v)", outside, entries, err)
	}
}

func TestDiscoverWellsSkipsWindowsJunctionWell(t *testing.T) {
	root := t.TempDir()
	wellsRoot := filepath.Join(root, "wells")
	outsideWell := filepath.Join(root, "outside_well")
	if err := os.MkdirAll(wellsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideWell, 0o755); err != nil {
		t.Fatal(err)
	}

	junctionWell := filepath.Join(wellsRoot, "Well 25-09")
	cmd := exec.Command("cmd", "/c", "mklink", "/J", junctionWell, outsideWell)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
	}

	d := NewDispatcher(&models.RulesConfig{ActivePads: []string{"25"}})
	wells, _, err := d.DiscoverWells(wellsRoot)
	if err != nil {
		t.Fatal(err)
	}
	if wells != 0 {
		t.Fatalf("DiscoverWells indexed junction well: count=%d", wells)
	}
}

func TestPathGuardBlocksSymlinkIfSupported(t *testing.T) {
	root := t.TempDir()
	outside := writeFileForTest(t, root, "secret.txt", "secret")
	incoming := filepath.Join(root, "incoming")
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(incoming, "25-09_report.txt")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("os.Symlink unavailable without privilege: %v", err)
	}
	if err := CheckSourceFileSafe(incoming, linkPath); err == nil {
		t.Fatal("CheckSourceFileSafe allowed symlink source")
	}
}
