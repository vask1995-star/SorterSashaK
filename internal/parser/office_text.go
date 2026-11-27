// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
)

const maxOfficeBytes = 32 << 20
const maxOfficeText = 1 << 20

// maxXLSBytes caps legacy BIFF8 workbooks, which are read whole.
const maxXLSBytes = 10 << 20

var xmlTagPattern = regexp.MustCompile(`<[^>]+>`)

// ExtractXLSXText returns workbook text stripped of XML markup.
func ExtractXLSXText(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > maxOfficeBytes {
		return "", nil
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()

	wanted := map[string]bool{"xl/sharedstrings.xml": true, "xl/worksheets/sheet1.xml": true}
	var out strings.Builder
	for _, entry := range zr.File {
		name := strings.ToLower(filepath.ToSlash(entry.Name))
		if !wanted[name] {
			continue
		}
		delete(wanted, name)
		rc, err := entry.Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxOfficeBytes))
		rc.Close()
		if err != nil {
			continue
		}
		out.WriteString(plainXML(data))
		out.WriteByte(' ')
	}
	return strings.TrimSpace(out.String()), nil
}

// ExtractXLSText scans BIFF8 workbooks (OLE2 compound documents) for UTF-16LE
// and Windows-1251 text runs, keeping cell order so the bottom row stays last.
func ExtractXLSText(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > maxXLSBytes {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := xlsRuns(raw)
	if len(text) > maxOfficeText {
		text = strings.ToValidUTF8(text[:maxOfficeText], " ")
	}
	return strings.TrimSpace(text), nil
}

// ExtractZIPText lists archive entry names so a generically named archive
// ("Check List Рейс 400.zip") can still reveal its pad/well.
func ExtractZIPText(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > maxOfficeBytes {
		return "", nil
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()

	var out strings.Builder
	for _, entry := range zr.File {
		out.WriteString(entry.Name)
		out.WriteByte(' ')
		if out.Len() > maxOfficeText {
			break
		}
	}
	text := out.String()
	if len(text) > maxOfficeText {
		text = text[:maxOfficeText]
	}
	return strings.TrimSpace(text), nil
}

func plainXML(data []byte) string {
	text := xmlTagPattern.ReplaceAllString(string(data), " ")
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">",
		"&quot;", `"`, "&apos;", "'").Replace(text)
}

// xlsRuns walks the workbook bytes once, emitting wide (UTF-16LE) and narrow
// (Windows-1251) runs in the order they appear.
func xlsRuns(raw []byte) string {
	var out strings.Builder
	var wide []uint16
	var narrow []byte
	flushWide := func() {
		if len(wide) >= 3 {
			out.WriteString(string(utf16.Decode(wide)))
			out.WriteByte(' ')
		}
		wide = wide[:0]
	}
	flushNarrow := func() {
		if len(narrow) >= 4 {
			out.WriteString(decodeCP1251(narrow))
			out.WriteByte(' ')
		}
		narrow = narrow[:0]
	}
	for i := 0; i+1 < len(raw); {
		unit := uint16(raw[i]) | uint16(raw[i+1])<<8
		if isMSGUnit(unit) {
			flushNarrow()
			wide = append(wide, unit)
			i += 2
			continue
		}
		if isXLSByte(raw[i]) {
			flushWide()
			narrow = append(narrow, raw[i])
			i++
			continue
		}
		flushWide()
		flushNarrow()
		i++
	}
	flushWide()
	flushNarrow()
	return out.String()
}

func decodeCP1251(raw []byte) string {
	var out strings.Builder
	for _, b := range raw {
		switch {
		case b >= 0xC0:
			out.WriteRune(rune(0x0410 + int(b) - 0xC0))
		case b == 0xA8:
			out.WriteRune('Ё')
		case b == 0xB8:
			out.WriteRune('ё')
		default:
			out.WriteByte(b)
		}
	}
	return out.String()
}

func isXLSByte(b byte) bool {
	return b == '\t' || b == '\r' || b == '\n' || b >= 0x20 && b != 0x7F
}
