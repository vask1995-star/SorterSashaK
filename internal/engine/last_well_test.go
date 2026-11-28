package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"drilling-dispatcher/internal/parser"
)

// xlsPayloadForTest builds a pseudo-BIFF8 body: one narrow ASCII row on top,
// then wide UTF-16LE rows separated by a control byte so runs stay separate.
func xlsPayloadForTest(asciiRow string, wideRows ...string) string {
	var buf []byte
	buf = append(buf, asciiRow...)
	buf = append(buf, 0x01)
	for _, row := range wideRows {
		for _, r := range row {
			buf = append(buf, byte(r), byte(r>>8))
		}
		buf = append(buf, 0x01)
	}
	return string(buf)
}

// TestXLSLastWellForPadRoutesBitRecords takes the bottom-most well of a
// cumulative bit record instead of the pad's latest well on disk.
func TestXLSLastWellForPadRoutesBitRecords(t *testing.T) {
	d, wellsRoot, incoming := newWellSetup(t, "Well 154-05", "Well 154-06")
	const name = "Russkoe 154 Bit_Records.xls"
	body := xlsPayloadForTest("Bit records 154-06", "154-01", "154-02", "154-05", "154-0512")
	src := writeFileForTest(t, incoming, name, body)

	res := d.ProcessFile(src, incoming, true)
	want := filepath.Join(wellsRoot, "Well 154-05",
		filepath.FromSlash("400_Perform Services/01 DD/09 Bit Reports"), name)
	if res.TargetPath != want {
		t.Fatalf("target = %q, want %q (%s)", res.TargetPath, want, res.Message)
	}
	if !strings.Contains(res.Message, "[Куст 154 -> Скв 154-05 из файла]") {
		t.Errorf("message = %q, want the from-file note", res.Message)
	}
}

// TestExtractLastWellForPadIgnoresSerials keeps digits-only neighbours exact.
func TestExtractLastWellForPadIgnoresSerials(t *testing.T) {
	text := "154-06 154-01; Скв 154-02; серийник 154-0512; итог 154-05Б"
	if got := parser.ExtractLastWellForPad(text, "154"); got != "154-05Б" {
		t.Errorf("well = %q, want %q", got, "154-05Б")
	}
	if got := parser.ExtractLastWellForPad(text, "217"); got != "" {
		t.Errorf("foreign pad = %q, want empty", got)
	}
}
