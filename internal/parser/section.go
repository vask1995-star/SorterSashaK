package parser

import "strings"

// sectionMarker maps a detection token onto the canonical hole-section folder.
type sectionMarker struct {
	token  string
	folder string
}

// sectionMarkers is ordered: explicit hole sizes win over descriptive names.
var sectionMarkers = []sectionMarker{
	{"295.3", "295.3"},
	{"220.7", "220.7"},
	{"155.6", "155.6"},
	{"транспорт", "Транспорт"},
	{"кондуктор", "Кондуктор"},
	{"эксплуатационная", "Эксплуатационная"},
	{"пилот", "Пилот"},
	{"хвостовик", "Хвостовик"},
}

// ExtractSectionFromText returns the hole section found in a filename or mail
// body, preferring the filename which is the more deliberate signal.
func ExtractSectionFromText(name, body string) string {
	if section := detectSection(name); section != "" {
		return section
	}
	return detectSection(body)
}

func detectSection(text string) string {
	if text == "" {
		return ""
	}
	// Plain substring matching is deliberate: RE2 \b is ASCII-only and misses
	// markers glued to digits or parentheses such as "166-07Б(Транспорт)".
	lower := strings.ToLower(text)
	for _, marker := range sectionMarkers {
		if strings.Contains(lower, marker.token) {
			return marker.folder
		}
	}
	return ""
}
