package engine

import (
	"os"
	"path/filepath"
	"testing"

	"drilling-dispatcher/internal/models"
	"drilling-dispatcher/internal/parser"
)

func TestCleanArchiveNameRejectsDotAndReserved(t *testing.T) {
	for _, bad := range []string{"..zip", "...zip", ".zip", "=WS_#12-..=.zip", "CON.zip"} {
		if got := cleanArchiveName(bad); got != "" {
			t.Errorf("cleanArchiveName(%q) = %q, want empty", bad, got)
		}
	}
}

func TestQHSECollisionRespectsOverwriteAndUndo(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 217-07")
	qhseDir := filepath.Join(wellsRoot, "Well 217-07", filepath.FromSlash("400_Perform Services/01 DD/16 Cheklist & HMS/100"))
	target := writeFileForTest(t, qhseDir, "JSA-RUS-BUR-SD-001A.pdf", "ORIGINAL JSA")

	innerZip := buildZipForTest(t, map[string]string{"JSA-RUS-BUR-SD-001A.pdf": "NEW JSA"}, false)
	outerZip := writeRawFileForTest(t, incoming, "Отчет по Run_100.zip", buildZipForTest(t, map[string]string{
		"Russkoe 217-07-100 QHSE.zip": string(innerZip),
	}, false))

	// Overwrite=false (default for Cheklist & HMS): existing file must remain untouched.
	rows := d.processFileRows(outerZip, incoming, false, "")
	if got := readContent(t, target); got != "ORIGINAL JSA" {
		t.Fatalf("QHSE Overwrite=false replaced existing file: %q", got)
	}
	if len(rows) < 2 || rows[0].Status != statusSkipped {
		t.Fatalf("expected skipped collision row, got %+v", rows)
	}

	// Overwrite=true with Undo: replaces file, creates backup, Undo restores ORIGINAL JSA.
	for i := range d.Rules.CategoryRules {
		if d.Rules.CategoryRules[i].Name == "Cheklist & HMS" {
			d.Rules.CategoryRules[i].Overwrite = true
		}
	}
	d.Undo = NewUndoRecorder()
	outerZip2 := writeRawFileForTest(t, incoming, "Отчет по Run_100.zip", buildZipForTest(t, map[string]string{
		"Russkoe 217-07-100 QHSE.zip": string(innerZip),
	}, false))
	d.processFileRows(outerZip2, incoming, false, "")
	if got := readContent(t, target); got != "NEW JSA" {
		t.Fatalf("QHSE Overwrite=true did not update file: %q", got)
	}

	manifest := filepath.Join(t.TempDir(), "last_run.json")
	if err := SaveLastRun(manifest, d.Undo.Manifest()); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifest); err != nil {
		t.Fatalf("UndoLastRun: %v", err)
	}
	if got := readContent(t, target); got != "ORIGINAL JSA" {
		t.Fatalf("Undo did not restore ORIGINAL JSA: %q", got)
	}
}

func TestInventoryCollisionRespectsOverwriteAndUndo(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 217-07")
	invName := "Inventory_217-07.zip"
	invDir := filepath.Join(wellsRoot, "Well 217-07", filepath.FromSlash("400_Perform Services/02 MWD/10 Inventory/Inventory_217-07"))
	existing := writeFileForTest(t, invDir, "item.xlsx", "ORIGINAL ITEM")

	src1 := writeZipForTest(t, incoming, invName, map[string]string{"item.xlsx": "UPDATED ITEM"})
	res1 := d.ProcessFile(src1, incoming, false)
	if res1.Status != statusMoved {
		t.Fatalf("res1 = %q / %q", res1.Status, res1.Message)
	}
	if got := readContent(t, existing); got != "ORIGINAL ITEM" {
		t.Fatalf("Inventory Overwrite=false overwrote existing item: %q", got)
	}

	for i := range d.Rules.CategoryRules {
		if d.Rules.CategoryRules[i].Name == "Inventory" {
			d.Rules.CategoryRules[i].Overwrite = true
		}
	}
	d.Undo = NewUndoRecorder()
	src2 := writeZipForTest(t, incoming, invName, map[string]string{"item.xlsx": "UPDATED ITEM"})
	res2 := d.ProcessFile(src2, incoming, false)
	if res2.Status != statusMoved {
		t.Fatalf("res2 = %q / %q", res2.Status, res2.Message)
	}
	if got := readContent(t, existing); got != "UPDATED ITEM" {
		t.Fatalf("Inventory Overwrite=true did not update item: %q", got)
	}
	// Second archive in _PROCESSED_ARCHIVES must NOT overwrite the first one.
	archivedEntries, err := os.ReadDir(filepath.Join(incoming, processedArchivesDir))
	if err != nil || len(archivedEntries) != 2 {
		t.Fatalf("_PROCESSED_ARCHIVES entries = %v (err=%v), want 2 preserved archives", entryNames(archivedEntries), err)
	}

	manifest := filepath.Join(t.TempDir(), "last_run.json")
	if err := SaveLastRun(manifest, d.Undo.Manifest()); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifest); err != nil {
		t.Fatalf("UndoLastRun: %v", err)
	}
	if got := readContent(t, existing); got != "ORIGINAL ITEM" {
		t.Fatalf("Undo did not restore Inventory item: %q", got)
	}
	if !pathExists(src2) {
		t.Fatalf("Undo did not restore Inventory archive")
	}
}

func TestWriteAttachmentErrorsAndMSGArcUndo(t *testing.T) {
	dir := t.TempDir()
	// Target path is an existing directory -> ReadFile returns non-NotExist error, must fail.
	if err := os.MkdirAll(filepath.Join(dir, "bad.xlsx"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := writeAttachment(dir, dir, dir, parser.MSGAttachment{Name: "bad.xlsx", Data: []byte("x")}, false, nil)
	if err == nil {
		t.Fatal("expected error when target is a directory")
	}

	// Overwrite=true + archiveMSG with Undo restores both attachment and source .msg.
	const wellDir = "7163000882-Russkoe-Pad 34-Well 34-02"
	const msgName = "RE_ Reliability_Russkoe_Pad 34_Well 34-02 Run 400.msg"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	for i := range d.Rules.CategoryRules {
		if d.Rules.CategoryRules[i].Name == "Reliability Export & Sheet" {
			d.Rules.CategoryRules[i].Overwrite = true
		}
	}
	targetDir := filepath.Join(wellsRoot, wellDir, filepath.FromSlash(reliabilitySub))
	attPath := writeFileForTest(t, targetDir, "Reliability_Run400.xlsx", "OLD ATT")
	msgSrc := writeRawFileForTest(t, incoming, msgName, buildMsgForTest(t, [][2]string{{"Reliability_Run400.xlsx", "NEW ATT"}}))

	d.Undo = NewUndoRecorder()
	live := d.ProcessFile(msgSrc, incoming, false)
	if live.Status != statusMoved {
		t.Fatalf("live = %q / %q", live.Status, live.Message)
	}
	if got := readContent(t, attPath); got != "NEW ATT" {
		t.Fatalf("attPath = %q, want NEW ATT", got)
	}

	manifest := filepath.Join(t.TempDir(), "last_run.json")
	if err := SaveLastRun(manifest, d.Undo.Manifest()); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifest); err != nil {
		t.Fatalf("UndoLastRun MSG: %v", err)
	}
	if got := readContent(t, attPath); got != "OLD ATT" {
		t.Fatalf("Undo did not restore attachment: %q", got)
	}
	if !pathExists(msgSrc) {
		t.Fatalf("Undo did not restore source .msg from _PROCESSED_MSG")
	}
}

func TestProcessedArchivesPreservesDistinctSameNameArchives(t *testing.T) {
	d, _, incoming := newWellSetup(t, "Well 154-05")
	d.Rules = &models.RulesConfig{
		ActivePads: []string{"154"},
		CategoryRules: []models.CategoryRule{{
			Name:            "Survey",
			TargetSubfolder: "400_Perform Services/01 DD/03 Survey",
			Keywords:        []string{"deviation"},
			Extensions:      []string{"xlsx"},
		}},
	}
	const zipName = "Русское 154-05 Рейс 400.zip"
	src1 := writeZipForTest(t, incoming, zipName, map[string]string{"Deviation_1.xlsx": "one"})
	d.ProcessFile(src1, incoming, false)

	src2 := writeZipForTest(t, incoming, zipName, map[string]string{"Deviation_2.xlsx": "two"})
	d.ProcessFile(src2, incoming, false)

	archDir := filepath.Join(incoming, processedArchivesDir)
	entries, err := os.ReadDir(archDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("_PROCESSED_ARCHIVES = %v (err=%v), want 2 preserved archives", entryNames(entries), err)
	}
}
