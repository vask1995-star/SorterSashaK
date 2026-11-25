package parser

import (
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractPDFTextPlainStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.pdf")
	content := "%PDF-1.4\n1 0 obj\n<< >>\nstream\n" +
		"BT /F1 12 Tf 72 720 Td (Русское 34-02 Наработка) Tj ET\n" +
		"endstream\nendobj\ntrailer\n<<>>\n%%EOF"
	writePDFForTest(t, path, []byte(content))

	got := ExtractPDFText(path)
	if !strings.Contains(got, "Русское 34-02") {
		t.Fatalf("ExtractPDFText = %q, want text with well reference", got)
	}
}

func TestExtractPDFTextFlateStream(t *testing.T) {
	var payload bytes.Buffer
	zw := zlib.NewWriter(&payload)
	_, _ = zw.Write([]byte("BT (Well 34-02) Tj ET"))
	_ = zw.Close()

	pdf := []byte("%PDF-1.4\n1 0 obj\n<< /Filter /FlateDecode >>\nstream\n")
	pdf = append(pdf, payload.Bytes()...)
	pdf = append(pdf, []byte("\nendstream\nendobj\n%%EOF")...)

	path := filepath.Join(t.TempDir(), "flate.pdf")
	writePDFForTest(t, path, pdf)

	if got := ExtractPDFText(path); !strings.Contains(got, "Well 34-02") {
		t.Fatalf("ExtractPDFText = %q, want decompressed text", got)
	}
}

func TestExtractPDFTextMissingFile(t *testing.T) {
	if got := ExtractPDFText(filepath.Join(t.TempDir(), "absent.pdf")); got != "" {
		t.Fatalf("ExtractPDFText = %q, want empty", got)
	}
}

func writePDFForTest(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
