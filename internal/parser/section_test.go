package parser

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// TestExtractSectionCyrillicMarkers covers RE2 \b failing on Cyrillic words,
// including markers glued to parentheses and extensions.
func TestExtractSectionCyrillicMarkers(t *testing.T) {
	cases := map[string]string{
		"166-07Б(Транспорт) оперативная интерпрет.msg": "Транспорт",
		"166-07Б(Кондуктор).msg":                       "Кондуктор",
		"166-07Б_Эксплуатационная_интерпретация.msg":   "Эксплуатационная",
		"166-07Б(Пилот).msg":                           "Пилот",
		"166-07Б(Хвостовик).pdf":                       "Хвостовик",
		"166-07Б_295.3mm.msg":                          "295.3",
	}
	for name, want := range cases {
		if got := ExtractSectionFromText(name, ""); got != want {
			t.Errorf("%s: section = %q, want %q", name, got, want)
		}
	}
}

// TestExtractMSGTextBodySections checks UTF-16LE and Windows-1251 bodies so
// hole sizes and Cyrillic sections are found even without a useful filename.
func TestExtractMSGTextBodySections(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"utf16.msg", utf16LE("тек_ забой 1232 м Транспорт"), "Транспорт"},
		{"utf16num.msg", utf16LE("интервал 220.7 м"), "220.7"},
		{"cp1251.msg", cp1251("Эксплуатационная интерпретация"), "Эксплуатационная"},
		{"cp1251num.msg", cp1251("интервал 155.6 м"), "155.6"},
	}
	for _, tc := range cases {
		path := filepath.Join(t.TempDir(), tc.name)
		if err := os.WriteFile(path, tc.raw, 0o644); err != nil {
			t.Fatal(err)
		}
		body, err := ExtractMSGText(path)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := ExtractSectionFromText("", body); got != tc.want {
			t.Errorf("%s: section = %q, want %q (body %q)", tc.name, got, tc.want, body)
		}
	}
}

func utf16LE(text string) []byte {
	units := utf16.Encode([]rune(text))
	raw := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		raw = append(raw, byte(unit), byte(unit>>8))
	}
	return raw
}

func cp1251(text string) []byte {
	raw := make([]byte, 0, len(text))
	for _, r := range text {
		switch {
		case r >= 'А' && r <= 'я':
			raw = append(raw, byte(0xC0+int(r-'А')))
		case r == 'Ё':
			raw = append(raw, 0xA8)
		case r == 'ё':
			raw = append(raw, 0xB8)
		default:
			raw = append(raw, byte(r))
		}
	}
	return raw
}
