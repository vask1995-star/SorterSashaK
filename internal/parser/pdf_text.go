// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const maxPDFBytes = 32 << 20

// ExtractPDFText returns the visible text of a PDF, best effort. Scanned,
// encrypted or CID-encoded documents may yield nothing, which callers treat
// as "no text available".
func ExtractPDFText(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxPDFBytes {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	var out strings.Builder
	var inflatedTotal int64
	for i, stream := range pdfStreams(raw) {
		if i >= maxPDFStreams || inflatedTotal >= maxPDFInflateTotal {
			break
		}
		payload := stream.data
		if stream.flate {
			payload = inflateLimited(stream.data, maxPDFInflateTotal-inflatedTotal)
			inflatedTotal += int64(len(payload))
		}
		out.WriteString(contentText(payload))
		if out.Len() >= maxPDFText {
			break
		}
	}

	text := out.String()
	if len(text) > maxPDFText {
		text = text[:maxPDFText]
	}
	return strings.TrimSpace(text)
}

// contentText keeps string operands of text objects (BT ... ET).
func contentText(data []byte) string {
	var out strings.Builder
	inText := false
	for i := 0; i < len(data); i++ {
		switch {
		case isPDFOperator(data, i, "BT"):
			inText = true
			i++
		case isPDFOperator(data, i, "ET"):
			inText = false
			i++
		case !inText:
		case data[i] == '(':
			text, next := literalString(data, i)
			out.WriteString(text)
			out.WriteByte(' ')
			i = next
		case data[i] == '<' && (i+1 >= len(data) || data[i+1] != '<'):
			text, next := hexString(data, i)
			out.WriteString(text)
			out.WriteByte(' ')
			i = next
		}
	}
	return out.String()
}

func isPDFOperator(data []byte, at int, op string) bool {
	if at+len(op) > len(data) || string(data[at:at+len(op)]) != op {
		return false
	}
	if at > 0 && isTokenByte(data[at-1]) {
		return false
	}
	end := at + len(op)
	return end >= len(data) || !isTokenByte(data[end])
}

func isTokenByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func literalString(data []byte, at int) (string, int) {
	var buf []byte
	depth := 0
	for i := at + 1; i < len(data); i++ {
		switch b := data[i]; b {
		case '\\':
			i++
			if i >= len(data) {
				return decodePDFString(buf), i
			}
			switch e := data[i]; e {
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			case 'b':
				buf = append(buf, '\b')
			case 'f':
				buf = append(buf, '\f')
			case '\r', '\n':
				if e == '\r' && i+1 < len(data) && data[i+1] == '\n' {
					i++
				}
			default:
				if e >= '0' && e <= '7' {
					value := int(e - '0')
					for n := 0; n < 2 && i+1 < len(data) && data[i+1] >= '0' && data[i+1] <= '7'; n++ {
						i++
						value = value*8 + int(data[i]-'0')
					}
					buf = append(buf, byte(value))
				} else {
					buf = append(buf, e)
				}
			}
		case '(':
			depth++
			buf = append(buf, b)
		case ')':
			if depth == 0 {
				return decodePDFString(buf), i
			}
			depth--
			buf = append(buf, b)
		default:
			buf = append(buf, b)
		}
	}
	return decodePDFString(buf), len(data) - 1
}

func hexString(data []byte, at int) (string, int) {
	var buf []byte
	half := -1
	for i := at + 1; i < len(data); i++ {
		if data[i] == '>' {
			return decodePDFString(buf), i
		}
		value, ok := hexValue(data[i])
		if !ok {
			continue
		}
		if half < 0 {
			half = value
			continue
		}
		buf = append(buf, byte(half<<4|value))
		half = -1
	}
	if half >= 0 {
		buf = append(buf, byte(half<<4))
	}
	return decodePDFString(buf), len(data) - 1
}

func hexValue(b byte) (int, bool) {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0'), true
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10, true
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10, true
	}
	return 0, false
}

// decodePDFString handles UTF-16 strings (BOM prefixed) and plain bytes.
func decodePDFString(raw []byte) string {
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return utf16String(raw[2:], false)
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return utf16String(raw[2:], true)
	}
	if !utf8.Valid(raw) {
		return strings.ToValidUTF8(string(raw), " ")
	}
	return string(raw)
}

func utf16String(raw []byte, littleEndian bool) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		if littleEndian {
			units = append(units, uint16(raw[i+1])<<8|uint16(raw[i]))
			continue
		}
		units = append(units, uint16(raw[i])<<8|uint16(raw[i+1]))
	}
	return string(utf16.Decode(units))
}
