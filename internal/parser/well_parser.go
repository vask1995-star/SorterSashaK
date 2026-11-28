// Package parser extracts well, pad and run identifiers from file names.
// Author: Кокорин Александр
package parser

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	leftBound  = `(?:^|[^\p{L}\p{N}])`
	rightBound = `(?:$|[^\p{L}\p{N}])`
	wellNumber = `(\d{1,3}\p{L}?)`
)

var (
	runPattern  = regexp.MustCompile(`(?i)` + leftBound + `(?:run|рейс|r)[._\s-]+(\d{2,4})` + rightBound)
	bhaPattern  = regexp.MustCompile(`(?i)` + leftBound + `(?:кнбк|bha)[._\s№-]+(\d{1,2})` + rightBound)
	extPattern  = regexp.MustCompile(`\.[\p{L}\p{N}]{1,6}$`)
	datePattern = regexp.MustCompile(`[._-]\d{6,8}$`)
	// day/month/year are range-checked so "34_34-02" is not mistaken for
	// 25.11.26 and "146_27_11_26_Source" loses its date instead of "146-27".
	twoDigitYearDate = regexp.MustCompile(`(^|[^\p{L}\p{N}])` +
		`(?:0[1-9]|[12]\d|3[01])[._-](?:0[1-9]|1[0-2])[._-](?:2\d|3[0-5])` +
		`($|[^\p{L}\p{N}])`)
	dottedPattern    = regexp.MustCompile(`[._-](0[1-9]|[12]\d|3[01])[._-](0[1-9]|1[0-2])[._-]\d{2,4}$`)
	dottedYearSuffix = regexp.MustCompile(`[._-]20\d{2}[._-](0[1-9]|1[0-2])[._-](0[1-9]|[12]\d|3[01])$`)
	// Leading dates must go first: "2026.11.25_" would otherwise expose "25"
	// as a bare pad when pad 25 is active.
	leadingYearDate = regexp.MustCompile(`^20\d{2}[._-](0[1-9]|1[0-2])[._-](0[1-9]|[12]\d|3[01])[._-]+`)
	leadingDayDate  = regexp.MustCompile(`^(0[1-9]|[12]\d|3[01])[._-](0[1-9]|1[0-2])[._-]\d{2,4}[._-]+`)
	// fullYearDate removes DD.MM.YYYY / YYYY.MM.DD anywhere, including dates
	// glued to trailing "=" or other punctuation, before wells are matched.
	fullYearDate = regexp.MustCompile(`(^|[^\p{L}\p{N}])(?:` +
		`(?:0[1-9]|[12]\d|3[01])[._-](?:0[1-9]|1[0-2])[._-](?:19|20)\d{2}` +
		`|(?:19|20)\d{2}[._-](?:0[1-9]|1[0-2])[._-](?:0[1-9]|[12]\d|3[01])` +
		`)($|[^\p{L}\p{N}])`)
	textDatePattern = regexp.MustCompile(`(?i)[._\-\s]+\d{1,2}[._\-\s]+` +
		`(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec` +
		`|янв|фев|мар|апр|май|мая|июн|июл|авг|сен|окт|ноя|дек)[a-zа-я]*[._\-\s]+\d{2,4}$`)
	// gluedEntityPrefix splits "Скв34-02" / "КП34" / "Well34-02" into
	// "Скв-34-02" so the pad patterns can see the number boundary.
	gluedEntityPrefix = regexp.MustCompile(`(?i)(скв|кп|куст|well|pad)\.?(\d)`)
)

type candidate struct {
	pad   string
	well  string
	start int
	end   int
}

// ExtractRun returns the run/BHA number found in filename, or "".
func ExtractRun(filename string) string {
	best, bestStart := "", -1
	for _, re := range []*regexp.Regexp{runPattern, bhaPattern} {
		loc := re.FindStringSubmatchIndex(filename)
		if loc == nil || (bestStart >= 0 && loc[0] >= bestStart) {
			continue
		}
		best, bestStart = filename[loc[2]:loc[3]], loc[0]
	}
	return best
}

// ExtractPadAndWell resolves the pad and well for filename using activePads.
// Wells win over bare pads; the earliest match in the name wins.
func ExtractPadAndWell(filename string, activePads []string) (string, string) {
	name := normalizeName(filename)

	var wells, pads []candidate
	for _, pad := range activePads {
		pad = strings.ToUpper(strings.TrimSpace(pad))
		if pad == "" {
			continue
		}
		q := regexp.QuoteMeta(pad)
		duplicate := compile(leftBound + q + "-" + q + "-" + wellNumber + rightBound)
		single := compile(leftBound + q + "-" + wellNumber + rightBound)
		standalone := compile(leftBound + q + rightBound)

		for _, loc := range duplicate.FindAllStringSubmatchIndex(name, -1) {
			wells = append(wells, candidate{pad, pad + "-" + name[loc[2]:loc[3]], loc[0], loc[1]})
		}
		for _, loc := range single.FindAllStringSubmatchIndex(name, -1) {
			if num := name[loc[2]:loc[3]]; num == pad {
				continue // "25-25" is a pad repetition, not a well
			}
			wells = append(wells, candidate{pad, pad + "-" + name[loc[2]:loc[3]], loc[0], loc[1]})
		}
		for _, loc := range standalone.FindAllStringSubmatchIndex(name, -1) {
			pads = append(pads, candidate{pad: pad, start: loc[0], end: loc[1]})
		}
	}

	if match, ok := earliest(wells); ok {
		return match.pad, match.well
	}
	if match, ok := earliest(pads); ok {
		return match.pad, ""
	}
	return "", ""
}

// ExtractPadAndWellFromText resolves pad/well from document body text. Wells
// are trusted anywhere; the whole text wins over line-by-line fallbacks.
func ExtractPadAndWellFromText(text string, activePads []string) (string, string) {
	if strings.TrimSpace(text) == "" {
		return "", ""
	}
	pad, well := ExtractPadAndWell(text, activePads)
	if well != "" {
		return pad, well
	}
	for _, line := range strings.Split(text, "\n") {
		if linePad, lineWell := ExtractPadAndWell(line, activePads); lineWell != "" {
			return linePad, lineWell
		}
	}
	return pad, ""
}

// ExtractLastWellForPad returns the last well token for pad in document order.
// Cumulative journals list the newest well in the bottom row, so the final
// match wins; neighbours must be non-alphanumeric to rule out serials/dates.
func ExtractLastWellForPad(text, pad string) string {
	pad = strings.ToUpper(strings.TrimSpace(pad))
	if pad == "" || text == "" {
		return ""
	}
	core := regexp.MustCompile(regexp.QuoteMeta(pad) + `-(\d{1,3}\p{L}?)`)
	locs := core.FindAllStringSubmatchIndex(text, -1)
	for i := len(locs) - 1; i >= 0; i-- {
		loc := locs[i]
		if !tokenBoundaryOK(text, loc[0], loc[1]) {
			continue
		}
		if num := text[loc[2]:loc[3]]; num != pad {
			return strings.ToUpper(pad + "-" + num)
		}
	}
	return ""
}

// tokenBoundaryOK reports whether text[start:end] is a standalone token; the
// boundary runes are checked by hand because RE2 cannot look around.
func tokenBoundaryOK(text string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(text[:start]); isAlnumRune(r) {
			return false
		}
	}
	if end < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[end:]); isAlnumRune(r) {
			return false
		}
	}
	return true
}

func isAlnumRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// normalizeName strips extension and trailing dates, then upper-cases the
// name so separators are uniform.
func normalizeName(filename string) string {
	name := extPattern.ReplaceAllString(filename, "")
	for changed := true; changed; {
		trimmed := leadingYearDate.ReplaceAllString(name, "")
		trimmed = leadingDayDate.ReplaceAllString(trimmed, "")
		trimmed = fullYearDate.ReplaceAllString(trimmed, "$1$2")
		trimmed = twoDigitYearDate.ReplaceAllString(trimmed, "$1-$2")
		trimmed = dottedPattern.ReplaceAllString(trimmed, "")
		trimmed = dottedYearSuffix.ReplaceAllString(trimmed, "")
		trimmed = textDatePattern.ReplaceAllString(trimmed, "")
		trimmed = datePattern.ReplaceAllString(trimmed, "")
		changed = trimmed != name
		name = trimmed
	}
	name = gluedEntityPrefix.ReplaceAllString(name, "$1-$2")
	name = strings.ToUpper(name)
	return strings.NewReplacer("_", "-", " ", "-", "\t", "-").Replace(name)
}

// earliest picks the match closest to the start of the name, preferring the
// longer match when two patterns fire at the same offset.
func earliest(items []candidate) (candidate, bool) {
	if len(items) == 0 {
		return candidate{}, false
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].start != items[j].start {
			return items[i].start < items[j].start
		}
		return items[i].end > items[j].end
	})
	return items[0], true
}

func compile(expr string) *regexp.Regexp {
	return regexp.MustCompile(expr)
}
