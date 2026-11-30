package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestCollectIncomingFilesExcludesUndoBackup(t *testing.T) {
	incoming := t.TempDir()
	writeFileForTest(t, incoming, "normal.pdf", "doc")
	writeFileForTest(t, filepath.Join(incoming, "_UNDO_BACKUP"), "old_backup.xlsx", "bak")

	files := CollectIncomingFiles(incoming)
	for _, f := range files {
		if strings.Contains(f, "old_backup.xlsx") {
			t.Fatalf("_UNDO_BACKUP leaked into CollectIncomingFiles: %v", files)
		}
	}
	if len(files) != 1 || files[0] != "normal.pdf" {
		t.Fatalf("files = %v, want [normal.pdf]", files)
	}
}

func TestDiscoverWellsLogsWellIDConflicts(t *testing.T) {
	wellsRoot := t.TempDir()
	for _, dir := range []string{"000001-Well 25-09", "000002-Well 25-09"} {
		if err := os.MkdirAll(filepath.Join(wellsRoot, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := NewDispatcher(&models.RulesConfig{ActivePads: []string{"25"}})
	count, _, err := d.DiscoverWells(wellsRoot)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("wells count = %d, want 2", count)
	}
	if len(d.WellConflicts) != 1 || !strings.Contains(d.WellConflicts[0], "25-09") {
		t.Fatalf("expected Well ID conflict recorded, got %v", d.WellConflicts)
	}
}

func TestCheckPathExistsDistinguishesErrors(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "missing.txt")
	exists, err := checkPathExists(absent)
	if err != nil || exists {
		t.Fatalf("absent checkPathExists = (%v, %v), want (false, nil)", exists, err)
	}
	// NUL byte triggers invalid argument error from Lstat (not ErrNotExist).
	exists, err = checkPathExists(absent + "\x00bad")
	if err == nil || exists {
		t.Fatalf("invalid path checkPathExists = (%v, %v), want (false, err)", exists, err)
	}
}
