package engine

import (
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
)

func TestUndoRestoresBitRecordsOverwrittenByArchive(t *testing.T) {
	const wellDir = "Well 217-07"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	d.Undo = NewUndoRecorder()

	bitDir := filepath.Join(wellsRoot, wellDir, filepath.FromSlash("400_Perform Services/01 DD/09 Bit Reports"))
	bitPath := writeFileForTest(t, bitDir, "Russkoe 217-07-100 Bit_Records.xlsx", "ORIGINAL BIT RECORDS")

	zipSrc := writeRawFileForTest(t, incoming, "Отчет по Run_100.zip", buildZipForTest(t, map[string]string{
		"Russkoe 217-07-100 Bit_Records.xlsx": "NEW ARCHIVE BIT RECORDS",
	}, false))

	rows := d.processFileRows(zipSrc, incoming, false, "")
	summary := rows[len(rows)-1]
	if summary.Status != statusMoved {
		t.Fatalf("archive summary = %q / %q", summary.Status, summary.Message)
	}
	if got := readContent(t, bitPath); got != "NEW ARCHIVE BIT RECORDS" {
		t.Fatalf("bit records not overwritten: %q", got)
	}

	manifest := filepath.Join(t.TempDir(), "last_run.json")
	if err := SaveLastRun(manifest, d.Undo.Manifest()); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifest); err != nil {
		t.Fatalf("UndoLastRun failed: %v", err)
	}
	if got := readContent(t, bitPath); got != "ORIGINAL BIT RECORDS" {
		t.Fatalf("original Bit_Records not restored: %q", got)
	}
	if !pathExists(zipSrc) {
		t.Fatalf("source archive %q was not restored", zipSrc)
	}
	if pathExists(manifest) {
		t.Fatalf("manifest %q should be removed after full undo", manifest)
	}
}

func TestUndoPartialFailurePreservesManifestAndAllowsSafeRetry(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	dst1 := writeFileForTest(t, filepath.Join(base, "Well 101-01"), "a.txt", "payload A")
	dst2 := writeFileForTest(t, filepath.Join(base, "Well 101-01"), "b.txt", "payload B")
	src1 := filepath.Join(incoming, "a.txt")
	src2 := filepath.Join(incoming, "b.txt")
	// Conflict at src1: user created a new file at src1 before running Undo.
	writeFileForTest(t, incoming, "a.txt", "new incoming A")

	manifestPath := filepath.Join(root, "last_run.json")
	err := SaveLastRun(manifestPath, LastRunManifest{
		Timestamp:   "2026-11-30T00:00:00Z",
		BaseRoot:    base,
		IncomingDir: incoming,
		Records: []UndoRecord{
			{Src: src1, Dst: dst1, Action: "move"},
			{Src: src2, Dst: dst2, Action: "move"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := UndoLastRun(manifestPath); err == nil {
		t.Fatal("expected partial failure error when src1 already exists")
	}
	if got := readContent(t, src1); got != "new incoming A" {
		t.Fatalf("existing src1 overwritten: %q", got)
	}
	if got := readContent(t, dst1); got != "payload A" {
		t.Fatalf("dst1 lost on failed undo: %q", got)
	}
	if got := readContent(t, src2); got != "payload B" {
		t.Fatalf("src2 was not rolled back: %q", got)
	}

	remaining, err := LoadLastRun(manifestPath)
	if err != nil || remaining == nil || len(remaining.Records) != 1 || remaining.Records[0].Src != src1 {
		t.Fatalf("manifest not preserved with unfinished record: %+v (err=%v)", remaining, err)
	}

	// Remove conflict and retry Undo.
	if err := os.Remove(src1); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifestPath); err != nil {
		t.Fatalf("retry UndoLastRun failed: %v", err)
	}
	if got := readContent(t, src1); got != "payload A" {
		t.Fatalf("src1 not restored on retry: %q", got)
	}
	if pathExists(manifestPath) {
		t.Fatalf("manifest still exists after full retry")
	}
}

func TestUndoRejectsInvalidManifestPathsAndMissingBackup(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	outside := writeFileForTest(t, root, "outside.txt", "keep outside")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		rec  UndoRecord
	}{
		{"outside_dst", UndoRecord{Src: filepath.Join(incoming, "a.txt"), Dst: outside, Action: "move"}},
		{"unc_src", UndoRecord{Src: `\\evil\share\a.txt`, Dst: filepath.Join(base, "a.txt"), Action: "move"}},
		{"missing_backup", UndoRecord{Dst: writeFileForTest(t, base, "b.txt", "new"), BackupPath: filepath.Join(incoming, "_UNDO_BACKUP", "missing.bak"), Action: "delete"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := filepath.Join(t.TempDir(), "last_run.json")
			if err := SaveLastRun(manifest, LastRunManifest{
				Timestamp:   "2026-11-30T00:00:00Z",
				BaseRoot:    base,
				IncomingDir: incoming,
				Records:     []UndoRecord{tc.rec},
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := UndoLastRunWithRoots(manifest, base, incoming); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if !pathExists(manifest) {
				t.Fatalf("manifest removed despite failed %s", tc.name)
			}
		})
	}
	if got := readContent(t, outside); got != "keep outside" {
		t.Fatalf("outside file modified: %q", got)
	}
}

func TestUndoMissingBackupAfterMoveSavesRestoreRetry(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "wells")
	incoming := filepath.Join(root, "incoming")
	dst := writeFileForTest(t, filepath.Join(base, "Well 101-01"), "doc.txt", "new doc")
	src := filepath.Join(incoming, "doc.txt")
	bak := filepath.Join(incoming, "_UNDO_BACKUP", "doc.bak")

	manifest := filepath.Join(root, "last_run.json")
	if err := SaveLastRun(manifest, LastRunManifest{
		Timestamp:   "2026-11-30T00:00:00Z",
		BaseRoot:    base,
		IncomingDir: incoming,
		Records:     []UndoRecord{{Src: src, Dst: dst, BackupPath: bak, Action: "move"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifest); err == nil {
		t.Fatal("expected error for missing backup")
	}
	if got := readContent(t, src); got != "new doc" {
		t.Fatalf("src not moved back: %q", got)
	}
	rem, err := LoadLastRun(manifest)
	if err != nil || rem == nil || len(rem.Records) != 1 || rem.Records[0].Action != "restore_backup" {
		t.Fatalf("expected restore_backup retry record, got %+v (err=%v)", rem, err)
	}
	writeFileForTest(t, filepath.Dir(bak), filepath.Base(bak), "old doc")
	if _, err := UndoLastRun(manifest); err != nil {
		t.Fatalf("retry restore_backup failed: %v", err)
	}
	if got := readContent(t, dst); got != "old doc" {
		t.Fatalf("dst not restored on retry: %q", got)
	}
}

func TestDeleteByRuleRestrictedToAllowedIncomingDir(t *testing.T) {
	root := t.TempDir()
	incoming := filepath.Join(root, "incoming")
	outside := writeFileForTest(t, root, "outside_act.pdf", "do not delete")
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}
	d := NewDispatcher(&models.RulesConfig{
		CategoryRules: []models.CategoryRule{{
			Name:     "Obsolete",
			Delete:   true,
			Keywords: []string{"outside_act"},
		}},
	})
	res := d.ProcessFile(outside, incoming, false)
	if res.Status != statusError {
		t.Fatalf("status = %q, want %q", res.Status, statusError)
	}
	if got := readContent(t, outside); got != "do not delete" {
		t.Fatalf("outside file deleted or damaged: %q", got)
	}
}
