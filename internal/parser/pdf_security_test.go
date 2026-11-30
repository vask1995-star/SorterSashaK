package parser

import (
	"bytes"
	"compress/zlib"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractPDFTextEnforcesStreamAndInflateBudgets(t *testing.T) {
	// Stream 1..300 are FlateDecode junk streams without BT/ET; text sits after maxPDFStreams.
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write(bytes.Repeat([]byte("junk "), 1000))
	_ = zw.Close()

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	for i := 0; i < maxPDFStreams+5; i++ {
		pdf.WriteString("1 0 obj\n<< /Filter /FlateDecode >>\nstream\n")
		pdf.Write(compressed.Bytes())
		pdf.WriteString("\nendstream\nendobj\n")
	}
	pdf.WriteString("999 0 obj\n<< >>\nstream\nBT (Well 25-09) Tj ET\nendstream\nendobj\n%%EOF")

	p := filepath.Join(t.TempDir(), "many_flate.pdf")
	writePDFForTest(t, p, pdf.Bytes())
	got := ExtractPDFText(p)
	if strings.Contains(got, "Well 25-09") {
		t.Fatalf("expected stream budget to stop before stream %d", maxPDFStreams+5)
	}

	// Total inflate budget test: many 32KiB flate streams exceeding maxPDFInflateTotal.
	var big bytes.Buffer
	zw2 := zlib.NewWriter(&big)
	_, _ = zw2.Write(bytes.Repeat([]byte("A"), maxPDFText))
	_ = zw2.Close()

	var pdf2 bytes.Buffer
	pdf2.WriteString("%PDF-1.4\n")
	streamsNeeded := int(maxPDFInflateTotal/maxPDFText) + 2
	for i := 0; i < streamsNeeded; i++ {
		pdf2.WriteString("1 0 obj\n<< /Filter /FlateDecode >>\nstream\n")
		pdf2.Write(big.Bytes())
		pdf2.WriteString("\nendstream\nendobj\n")
	}
	pdf2.WriteString("999 0 obj\n<< >>\nstream\nBT (Well 34-02) Tj ET\nendstream\nendobj\n%%EOF")

	p2 := filepath.Join(t.TempDir(), "inflate_budget.pdf")
	writePDFForTest(t, p2, pdf2.Bytes())
	got2 := ExtractPDFText(p2)
	if strings.Contains(got2, "Well 34-02") {
		t.Fatalf("expected total inflate budget to stop before trailing stream")
	}
}
