package engine

import (
	"path/filepath"
	"testing"
)

// TestADIBitRecordsRouting locks the ADI extension and Bit records keyword set.
func TestADIBitRecordsRouting(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05")
	cases := []struct{ name, sub string }{
		{"154-05-1_0400.adi", "400_Perform Services/01 DD/02 ADI"},
		{"Russkoe 154 Bit_Records.xls", "400_Perform Services/01 DD/08 Bit records"},
	}
	for _, tc := range cases {
		res := d.ProcessFile(writeFileForTest(t, incoming, tc.name, "payload"), incoming, true)
		want := filepath.Join(wellsRoot, "Well 154-05", filepath.FromSlash(tc.sub), tc.name)
		if res.TargetPath != want {
			t.Errorf("%s: target = %q, want %q (%s)", tc.name, res.TargetPath, want, res.Message)
		}
	}
}

// TestZipEntryWellFallbackRoutesChecklist recovers the well from archive entry
// names when the archive name itself carries only "Рейс 400".
func TestZipEntryWellFallbackRoutesChecklist(t *testing.T) {
	const wellDir = "7163000897-Russkoe-Pad 154-Well 154-05"
	d, wellsRoot, incoming := newWellSetup(t, wellDir)
	const name = "Check List Рейс 400.zip"
	src := writeZipForTest(t, incoming, name, map[string]string{"154-05_Checklist.pdf": "pdf"})
	res := d.ProcessFile(src, incoming, true)
	want := filepath.Join(wellsRoot, wellDir,
		filepath.FromSlash("400_Perform Services/01 DD/16 Cheklist & HMS/400"), name)
	if res.TargetPath != want {
		t.Fatalf("target = %q, want %q (%s)", res.TargetPath, want, res.Message)
	}
}

// TestActualBHAAndDrillingParametersRouting keeps КНБК files out of Tool Test
// and routes DSR / RTF angle notes to Drilling parameters & Slide Sheet.
func TestActualBHAAndDrillingParametersRouting(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-04", "Well 154-05")
	const dp = "400_Perform Services/01 DD/10 Drilling parameters & Slide Sheet"
	cases := []struct{ name, wellDir, sub string }{
		{
			"Русское 154-05-400 КНБК№5_155.6mm_отход от клина H_ВЗД_DGWD.pdf",
			"Well 154-05", "400_Perform Services/01 DD/04 Actual BHA",
		},
		{"Russkoe 154-05-400 DrillingParameters.pdf", "Well 154-05", dp},
		{"Russkoe 154-05-400_DSR.xlsx", "Well 154-05", dp},
		{
			"КНБК#4_Русское КП 154 Скв.154-04_Разница углов при срезки с клина.rtf",
			"Well 154-04", dp,
		},
	}
	for _, tc := range cases {
		res := d.ProcessFile(writeFileForTest(t, incoming, tc.name, "payload"), incoming, true)
		want := filepath.Join(wellsRoot, tc.wellDir, filepath.FromSlash(tc.sub), tc.name)
		if res.TargetPath != want {
			t.Errorf("%s: target = %q, want %q (%s)", tc.name, res.TargetPath, want, res.Message)
		}
	}
}
