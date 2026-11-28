package engine

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"drilling-dispatcher/internal/models"
)

const cp866TestTable = "АБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ" +
	"абвгдежзийклмноп" +
	"░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧" +
	"╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀" +
	"рстуфхцчшщъыьэюя" +
	"ЁёЄєЇїЎў°∙·√№¤■\u00a0"

func encodeCP866(t *testing.T, text string) string {
	t.Helper()
	index := make(map[rune]byte, 128)
	for i, r := range []rune(cp866TestTable) {
		index[r] = byte(0x80 + i)
	}
	buf := make([]byte, 0, len(text))
	for _, r := range text {
		if r < 0x80 {
			buf = append(buf, byte(r))
			continue
		}
		b, ok := index[r]
		if !ok {
			t.Fatalf("no CP866 mapping for %q", r)
		}
		buf = append(buf, b)
	}
	return string(buf)
}

func buildZipForTest(t *testing.T, entries map[string]string, cp866 bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for entry, content := range entries {
		header := &zip.FileHeader{Name: entry, Method: zip.Deflate}
		if cp866 {
			header.Name = encodeCP866(t, entry)
			header.NonUTF8 = true
		}
		w, err := zw.CreateHeader(header)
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
	return buf.Bytes()
}

func archiveRow(rows []models.DispatchResult, base string) (models.DispatchResult, bool) {
	for _, row := range rows {
		if strings.HasSuffix(row.FileName, base) {
			return row, true
		}
	}
	return models.DispatchResult{}, false
}

// TestFieldArchivePerFileRowsCP866 covers the full Отчет по Run_100.zip flow:
// CP866 names, sibling well inference, QHSE nested unpack, MPR/Fishing/BHA,
// 09 Bit Reports and 03 Survey routing, and per-file ProcessResult rows.
func TestFieldArchivePerFileRowsCP866(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 217-07")
	d.Undo = NewUndoRecorder()
	wellDir := filepath.Join(wellsRoot, "Well 217-07")
	dd := "400_Perform Services/01 DD"

	qhse := buildZipForTest(t, map[string]string{
		"JSA-RUS-BUR-SD-001A.pdf":         "jsa",
		"CL-RUS-BUR-SD-DD401.pdf":         "cl",
		"чек лист JSA-RUS-BUR-SD-003.pdf": "radiation",
	}, true)

	entries := map[string]string{
		"RUSS_217_217-07_CND_INCL_MD_474м (10м).xlsx":                              "incl",
		"Russkoe_217-07_КНБК №2_295.3mm_кондуктор_ЕМ.pdf":                          "bha pdf",
		"Russkoe_217-07_КНБК №2_295.3mm_кондуктор_ЕМ.xlsx":                         "bha xlsx",
		"Russkoe 217-07-100 Motor Performance Report.pdf":                          "mpr",
		"Russkoe 217-07-100 Fishing_КНБК№2_295.3mm_кондуктор_ВЗД_ЕМ.xlsx":          "fishing",
		"Russkoe 217-07-100 Наработка ДР-240 М 34.64_OK_sn_2504_003_100655144.pdf": "wear",
		"Russkoe 217-07-100 QHSE.zip":                                              string(qhse),
		"Russkoe 217-07-100 Bit_Records.xlsx":                                      "bits",
	}
	src := writeRawFileForTest(t, incoming, "Отчет по Run_100.zip", buildZipForTest(t, entries, true))

	dryRows := d.processFileRows(src, incoming, true, "")
	if got := dryRows[len(dryRows)-1]; !strings.Contains(got.Message, "0 в карантин") {
		t.Fatalf("dry summary = %q, want no quarantine", got.Message)
	}
	if len(dryRows) != 11 {
		t.Fatalf("dry rows = %d, want 10 files + summary", len(dryRows))
	}

	liveRows := d.processFileRows(src, incoming, false, "")
	summary := liveRows[len(liveRows)-1]
	if summary.Status != statusMoved || !strings.Contains(summary.Message, "10 в Nextcloud") {
		t.Fatalf("live summary = %q / %q", summary.Status, summary.Message)
	}
	want := map[string]string{
		"RUSS_217_217-07_CND_INCL_MD_474м (10м).xlsx":                              dd + "/03 Survey",
		"Russkoe_217-07_КНБК №2_295.3mm_кондуктор_ЕМ.pdf":                          dd + "/04 Actual BHA",
		"Russkoe_217-07_КНБК №2_295.3mm_кондуктор_ЕМ.xlsx":                         dd + "/04 Actual BHA",
		"Russkoe 217-07-100 Motor Performance Report.pdf":                          dd + "/17 MPR - JPR/MPR",
		"Russkoe 217-07-100 Fishing_КНБК№2_295.3mm_кондуктор_ВЗД_ЕМ.xlsx":          dd + "/13 Fishing diagrams",
		"Russkoe 217-07-100 Наработка ДР-240 М 34.64_OK_sn_2504_003_100655144.pdf": dd + "/17 MPR - JPR/Наработка ВЗД",
		"Russkoe 217-07-100 Bit_Records.xlsx":                                      dd + "/09 Bit Reports",
	}
	for base, sub := range want {
		row, ok := archiveRow(liveRows, base)
		if !ok {
			t.Fatalf("%q: row not found", base)
		}
		wantPath := filepath.Join(wellDir, filepath.FromSlash(sub), base)
		if row.TargetPath != wantPath || !pathExists(wantPath) {
			t.Errorf("%s: target = %q, want %q", base, row.TargetPath, wantPath)
		}
		if strings.Contains(row.FileName, "\uFFFD") {
			t.Errorf("%s: name still contains replacement chars", base)
		}
	}
	if row, _ := archiveRow(liveRows, "Наработка ДР-240 М 34.64_OK_sn_2504_003_100655144.pdf"); strings.Contains(row.TargetPath, "Cheklist") {
		t.Errorf("serial _sn_2504_003_ hijacked into Cheklist & HMS: %q", row.TargetPath)
	}

	qhseDir := filepath.Join(wellDir, filepath.FromSlash(dd+"/16 Cheklist & HMS/100"))
	for _, name := range []string{"JSA-RUS-BUR-SD-001A.pdf", "CL-RUS-BUR-SD-DD401.pdf", "чек лист JSA-RUS-BUR-SD-003.pdf"} {
		if !pathExists(filepath.Join(qhseDir, name)) {
			t.Errorf("QHSE entry %q was not unpacked into %q", name, qhseDir)
		}
	}
	if !pathExists(filepath.Join(incoming, processedArchivesDir, "Отчет по Run_100.zip")) {
		t.Errorf("archive was not moved to %s", processedArchivesDir)
	}

	deletes := 0
	for _, record := range d.Undo.Records {
		if record.Action == "delete" && record.Src == "" && pathExists(record.Dst) {
			deletes++
		}
	}
	if deletes != 10 {
		t.Fatalf("undo delete records = %d, want 10", deletes)
	}

	manifest := filepath.Join(t.TempDir(), "last_run.json")
	if err := SaveLastRun(manifest, d.Undo.Manifest()); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoLastRun(manifest); err != nil {
		t.Fatalf("UndoLastRun: %v", err)
	}
	if pathExists(filepath.Join(wellDir, filepath.FromSlash(want["Russkoe 217-07-100 Bit_Records.xlsx"]), "Russkoe 217-07-100 Bit_Records.xlsx")) {
		t.Errorf("undo did not remove extracted files")
	}
	if !pathExists(filepath.Join(incoming, "Отчет по Run_100.zip")) {
		t.Errorf("undo did not restore the source archive")
	}
}

// TestQueueDecodesCP866Entries checks metadata-only zip inspection too.
func TestQueueDecodesCP866Entries(t *testing.T) {
	sorter := t.TempDir()
	writeRawFileForTest(t, sorter, "Отчет.zip", buildZipForTest(t, map[string]string{
		"Russkoe_217-07_КНБК №2_295.3mm_кондуктор_ЕМ.pdf": "bha",
	}, true))
	files := CollectIncomingFiles(sorter)
	var found bool
	for _, name := range files {
		if strings.Contains(name, "КНБК №2") && !strings.Contains(name, "\uFFFD") {
			found = true
		}
	}
	if !found {
		t.Fatalf("queued CP866 entry not decoded: %v", files)
	}
}
