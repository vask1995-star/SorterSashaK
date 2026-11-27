// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ExtractMSGText scans binary Outlook messages for UTF-8, UTF-16LE and
// Windows-1251 runs so Cyrillic sections and hole sizes survive compression.
func ExtractMSGText(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > maxOfficeBytes {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.ToValidUTF8(utf16Runs(raw)+" "+utf8Runs(raw)+" "+cp1251Runs(raw), " ")
	if len(text) > maxOfficeText {
		text = strings.ToValidUTF8(text[:maxOfficeText], " ")
	}
	return strings.TrimSpace(text), nil
}

func utf16Runs(raw []byte) string {
	var out strings.Builder
	var units []uint16
	flush := func() {
		if len(units) >= 4 {
			out.WriteString(string(utf16.Decode(units)))
			out.WriteByte(' ')
		}
		units = units[:0]
	}
	for i := 0; i+1 < len(raw); {
		unit := uint16(raw[i]) | uint16(raw[i+1])<<8
		if isMSGUnit(unit) {
			units = append(units, unit)
			i += 2
			continue
		}
		flush()
		i++
	}
	flush()
	return out.String()
}

func isMSGUnit(unit uint16) bool {
	return unit == '\t' || unit == '\r' || unit == '\n' ||
		unit >= 0x20 && unit <= 0x7E || unit >= 0x0400 && unit <= 0x04FF ||
		unit == 0x2116 || unit == 0x00AB || unit == 0x00BB || unit == 0x2013 || unit == 0x2014
}

// cp1251Runs recovers Windows-1251 body text; runs without Cyrillic letters
// are dropped so plain headers cannot shadow the mail body.
func cp1251Runs(raw []byte) string {
	var out strings.Builder
	start := -1
	flush := func(end int) {
		if start >= 0 && end-start >= 6 {
			if text := decodeCP1251(raw[start:end]); hasCyrillic(text) {
				out.WriteString(text)
				out.WriteByte(' ')
			}
		}
		start = -1
	}
	for i, b := range raw {
		if isXLSByte(b) {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
	}
	flush(len(raw))
	return out.String()
}

func hasCyrillic(text string) bool {
	for _, r := range text {
		if r >= 0x0400 && r <= 0x04FF {
			return true
		}
	}
	return false
}

func utf8Runs(raw []byte) string {
	var out strings.Builder
	start := -1
	flush := func(end int) {
		if start >= 0 && end-start >= 4 && utf8.Valid(raw[start:end]) {
			out.Write(raw[start:end])
			out.WriteByte(' ')
		}
		start = -1
	}
	for i, b := range raw {
		if isUTF8Byte(b) {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
	}
	flush(len(raw))
	return out.String()
}

func isUTF8Byte(b byte) bool {
	return b == '\t' || b == '\r' || b == '\n' || b >= 0x20 && b <= 0x7E || b >= 0x80
}
