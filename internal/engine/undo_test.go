package engine

import (
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestUndoLastRunRestoresMovedAndOverwrittenFiles(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	if err := os.MkdirAll(filepath.Join(base, "well_101"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}

	rules := &models.RulesConfig{
		ActivePads: []string{"101"},
		CategoryRules: []models.CategoryRule{{
			Name:            "Акты",
			TargetSubfolder: "Документы",
			Keywords:        []string{"act"},
			Extensions:      []string{"txt"},
			Overwrite:       true,
		}},
	}
	d := NewDispatcher(rules)
	if _, _, err := d.DiscoverWells(base); err != nil {
		t.Fatalf("DiscoverWells: %v", err)
	}

	src := writeFileForTest(t, incoming, "well_101_act.txt", "new payload")
	dry := d.ProcessFile(src, incoming, true)
	if dry.Status != statusDryRun {
		t.Fatalf("dry run status = %s (%s)", dry.Status, dry.Message)
	}
	if dry.TargetPath == "" {
		t.Fatal("dry run has no target path")
	}
	writeFileForTest(t, filepath.Dir(dry.TargetPath), filepath.Base(dry.TargetPath), "old payload")

	d.Undo = NewUndoRecorder()
	live := d.ProcessFile(src, incoming, false)
	if live.Status != statusMoved {
		t.Fatalf("live status = %s (%s)", live.Status, live.Message)
	}
	if len(d.Undo.Records) != 1 {
		t.Fatalf("records = %d, want 1", len(d.Undo.Records))
	}
	if d.Undo.Records[0].BackupPath == "" {
		t.Fatal("overwritten destination was not backed up")
	}

	manifestPath := filepath.Join(root, "last_run.json")
	if err := SaveLastRun(manifestPath, d.Undo.Manifest()); err != nil {
		t.Fatalf("SaveLastRun: %v", err)
	}

	logs, err := UndoLastRun(manifestPath)
	if err != nil {
		t.Fatalf("UndoLastRun: %v", err)
	}
	if len(logs) < 2 {
		t.Fatalf("undo log = %v, want move + restore lines", logs)
	}

	data, err := os.ReadFile(src)
	if err != nil || string(data) != "new payload" {
		t.Fatalf("source not restored: %q, %v", data, err)
	}
	data, err = os.ReadFile(dry.TargetPath)
	if err != nil || string(data) != "old payload" {
		t.Fatalf("overwritten file not restored: %q, %v", data, err)
	}
	if _, err := os.Stat(manifestPath); !os.IsNotExist(err) {
		t.Fatalf("last_run.json still present: %v", err)
	}
}
