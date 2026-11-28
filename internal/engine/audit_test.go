package engine

import (
	"path/filepath"
	"testing"
)

const auditSurvey = "400_Perform Services/01 DD/03 Survey"
const auditChecklist = "400_Perform Services/01 DD/16 Cheklist & HMS"

// TestAuditWellRunsRequiredAndConditional covers a complete 220.7 run: all
// mandatory documents are in Nextcloud and conditional items stay optional.
func TestAuditWellRunsRequiredAndConditional(t *testing.T) {
	wellDir := t.TempDir()
	write := func(sub, name string) {
		writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(sub)), name, "payload")
	}
	write("400_Perform Services/01 DD/02 ADI", "154-05.adi")
	write("400_Perform Services/01 DD/04 Actual BHA", "КНБК_220.7mm.xlsx")
	write("400_Perform Services/01 DD/04 Actual BHA", "КНБК_220.7mm.pdf")
	write("400_Perform Services/01 DD/05 BHA reports", "BHA Performance_220.7.pdf")
	write("400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet", "DrillingParameters_220.7.pdf")
	write("400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet", "Performance report_220.7.xlsx")
	write("400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet", "SlideRotor_220.7.xlsx")
	write(auditSurvey, "Deviation_интерполяция 10м.xlsx")
	write("400_Perform Services/01 DD/13 Fishing diagrams", "Fishing diagrams.pdf")
	write(auditChecklist+"/400", "CL-RUS-BUR-SD-DD401.pdf")
	write(auditChecklist+"/400", "CL-RUS-BUR-SD-MWD402.pdf")
	write(auditChecklist+"/400", "JSA-RUS-BUR-SD-001A.pdf")
	write(auditChecklist+"/400", "JSA-RUS-BUR-SD-001B.pdf")
	write(auditChecklist, "JSA-RUS-BUR-SD-003 Radiation.pdf")
	write("400_Perform Services/01 DD/09 Bit Reports", "FO-RUS-BUR-SD-401.xlsx")
	write("600_Complete Reports/02 EOWR/2 - FINAL REPORT", "Russkoe 154-05 EOWR.doc")

	audit := AuditWellRuns(wellDir, "154-05", nil)
	if audit.Section != "220.7" {
		t.Errorf("section = %q, want 220.7", audit.Section)
	}
	card := auditCard(t, audit, "400")
	if card.Required != 13 || card.Found != 13 {
		t.Errorf("required/found = %d/%d, want 13/13", card.Required, card.Found)
	}
	slide := auditItem(card, "slide_rotor")
	if !slide.Required || slide.Status != auditOK {
		t.Errorf("SlideRotor = required %v / %s, want required OK", slide.Required, slide.Status)
	}
	jpr := auditItem(card, "jpr")
	if jpr.Required || jpr.Status != auditOptional {
		t.Errorf("JPR = required %v / %s, want optional", jpr.Required, jpr.Status)
	}
	if item := wellAuditItem(audit, "bit_records"); item.Status != auditOK {
		t.Errorf("Bit_Records = %s, want OK", item.Status)
	}
	if item := wellAuditItem(audit, "eowr"); item.Status != auditOK {
		t.Errorf("EOWR = %s, want OK", item.Status)
	}
}

// TestAuditWellRuns295OptionalSlideRotorAndQueue checks that SlideRotor is
// optional for 295.3, queued files are IN_QUEUE and absent required files MISSING.
func TestAuditWellRuns295OptionalSlideRotorAndQueue(t *testing.T) {
	wellDir := t.TempDir()
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/04 Actual BHA")),
		"КНБК_295.3mm.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditChecklist+"/400")),
		"CL-RUS-BUR-SD-DD401.pdf", "payload")

	queue := []string{"Deviation_295.3_10м.xlsx"}
	audit := AuditWellRuns(wellDir, "154-05", queue)
	if audit.Section != "295.3" {
		t.Fatalf("section = %q, want 295.3", audit.Section)
	}
	if len(audit.Runs) != 1 || audit.Runs[0] != "400" {
		t.Fatalf("runs = %v, want [400]", audit.Runs)
	}
	card := auditCard(t, audit, "400")
	if card.Required != 12 {
		t.Errorf("required = %d, want 12 (SlideRotor is optional)", card.Required)
	}
	slide := auditItem(card, "slide_rotor")
	if slide.Required || slide.Status != auditOptional {
		t.Errorf("SlideRotor = required %v / %s, want optional", slide.Required, slide.Status)
	}
	deviation := auditItem(card, "deviation")
	if deviation.Status != auditInQueue || deviation.FileName != queue[0] {
		t.Errorf("Deviation = %s / %q, want IN_QUEUE / %q", deviation.Status, deviation.FileName, queue[0])
	}
	if item := auditItem(card, "performance_report"); item.Status != auditMissing {
		t.Errorf("Performance report = %s, want MISSING", item.Status)
	}
}

// TestAuditScanOnlyCanonicalSubdirs proves the audit never walks the whole
// well tree: root files, unrelated folders and deep archives are ignored.
func TestAuditScanOnlyCanonicalSubdirs(t *testing.T) {
	wellDir := t.TempDir()
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditSurvey)),
		"Deviation_220.7.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, "900_Unrelated"),
		"Deviation_220.7.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditSurvey+"/Archive/2026")),
		"Deviation_220.7.xlsx", "payload")
	writeFileForTest(t, wellDir, "Deviation_220.7.xlsx", "payload")

	files := scanWellFiles(wellDir)
	if len(files) != 1 {
		t.Fatalf("scanWellFiles = %+v, want only the canonical survey file", files)
	}
	if files[0].base != "Deviation_220.7.xlsx" || files[0].rel != auditSurvey+"/Deviation_220.7.xlsx" {
		t.Errorf("file = %+v, want %s/Deviation_220.7.xlsx", files[0], auditSurvey)
	}
}

// TestAuditWellRunsMissingFolders checks that an empty well returns a clean
// report with MISSING required items instead of panicking or walking forever.
func TestAuditWellRunsMissingFolders(t *testing.T) {
	audit := AuditWellRuns(t.TempDir(), "154-05", nil)
	if len(audit.Runs) != 0 || len(audit.Cards) != 0 {
		t.Fatalf("runs/cards = %v/%d, want empty", audit.Runs, len(audit.Cards))
	}
	if len(audit.WellItems) != len(auditWellItems) {
		t.Fatalf("well items = %d, want %d", len(audit.WellItems), len(auditWellItems))
	}
	for _, item := range audit.WellItems {
		if item.Required && item.Status != auditMissing {
			t.Errorf("%s = %s, want MISSING", item.Key, item.Status)
		}
	}
}

// TestAuditQueuedFieldReportArchive inspects a SorterFolder zip metadata-only
// so the field report checklist is visible before the archive is unpacked.
func TestAuditQueuedFieldReportArchive(t *testing.T) {
	wellDir := t.TempDir()
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/04 Actual BHA")),
		"КНБК_295.3mm.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditChecklist+"/100")),
		"readme.txt", "payload")

	sorter := t.TempDir()
	writeZipForTest(t, sorter, "Russkoe 146-06-100 Отчет.zip", map[string]string{
		"чек листы/Russkoe 146-06-100 CL-RUS-BUR-SD-DD401.xlsx": "payload",
		"JSA-RUS-BUR-SD-001A PU.xlsx":                           "payload",
		"JSA-RUS-BUR-SD-001B LD.xlsx":                           "payload",
		"Russkoe 146-06 EOWR.doc":                               "payload",
		"Russkoe 146-06-100 295.3_Deviation_476м.xlsx":          "payload",
		"Russkoe 146-06-100 Bit_Records.xls":                    "payload",
	})

	queue := CollectIncomingFiles(sorter)
	audit := AuditWellRuns(wellDir, "146-06", queue)
	card := auditCard(t, audit, "100")
	for _, key := range []string{"dd401", "jsa_001a", "jsa_001b", "deviation"} {
		if item := auditItem(card, key); item.Status != auditInQueue {
			t.Errorf("%s = %s / %q, want IN_QUEUE", key, item.Status, item.FileName)
		}
	}
	if item := auditItem(card, "mwd402"); item.Status != auditMissing {
		t.Errorf("MWD402 = %s, want MISSING", item.Status)
	}
	for _, key := range []string{"bit_records", "eowr"} {
		if item := wellAuditItem(audit, key); item.Status != auditInQueue {
			t.Errorf("%s = %s / %q, want IN_QUEUE", key, item.Status, item.FileName)
		}
	}
	if item := wellAuditItem(audit, "bit_records"); item.FileName != "Russkoe 146-06-100 Bit_Records.xls" {
		t.Errorf("Bit_Records file = %q, want inner zip name", item.FileName)
	}
}

// TestAuditQueueAcceptsExcelAndDoubleExtension covers Excel checklists and
// "Performance report-295.3 MD 476.xlsx.xlsx" double extensions.
func TestAuditQueueAcceptsExcelAndDoubleExtension(t *testing.T) {
	wellDir := t.TempDir()
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash("400_Perform Services/01 DD/04 Actual BHA")),
		"КНБК_295.3mm.xlsx", "payload")
	writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(auditChecklist+"/100")),
		"readme.txt", "payload")

	queue := []string{
		"Performance report-295.3 MD 476.xlsx.xlsx",
		"CL-RUS-BUR-SD-DD401.XLSX",
	}
	card := auditCard(t, AuditWellRuns(wellDir, "146-06", queue), "100")
	for _, key := range []string{"performance_report", "dd401"} {
		if item := auditItem(card, key); item.Status != auditInQueue {
			t.Errorf("%s = %s, want IN_QUEUE", key, item.Status)
		}
	}
}

func auditCard(t *testing.T, audit WellAudit, run string) RunAudit {
	t.Helper()
	for _, card := range audit.Cards {
		if card.Run == run {
			return card
		}
	}
	t.Fatalf("run %q not found in %v", run, audit.Runs)
	return RunAudit{}
}

func auditItem(card RunAudit, key string) AuditItem {
	for _, item := range card.Items {
		if item.Key == key {
			return item
		}
	}
	return AuditItem{}
}

func wellAuditItem(audit WellAudit, key string) AuditItem {
	for _, item := range audit.WellItems {
		if item.Key == key {
			return item
		}
	}
	return AuditItem{}
}

// TestAuditNamedRunSubfolders covers "Run 100" / "Рейс 300" run folders.
func TestAuditNamedRunSubfolders(t *testing.T) {
	wellDir := t.TempDir()
	write := func(sub string) {
		writeFileForTest(t, filepath.Join(wellDir, filepath.FromSlash(sub)), "CL-RUS-BUR-SD-DD401.pdf", "payload")
	}
	for _, sub := range []string{auditChecklist + "/Run 100", auditChecklist + "/Run 200",
		auditChecklist + "/Рейс 300", auditChecklist + "/Чек-листы 400"} {
		write(sub)
	}

	audit := AuditWellRuns(wellDir, "154-05", nil)
	for _, run := range []string{"100", "200", "300", "400"} {
		card := auditCard(t, audit, run)
		if item := auditItem(card, "dd401"); item.Status != auditOK {
			t.Errorf("run %s: dd401 = %s / %q, want OK", run, item.Status, item.FileName)
		}
	}
}
