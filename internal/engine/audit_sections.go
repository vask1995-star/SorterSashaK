package engine

import "strings"

// sectionCodeOf maps survey section codes onto the canonical hole section.
func sectionCodeOf(lower string) string {
	switch {
	case hasCodeToken(lower, "cnd"):
		return "295.3"
	case hasCodeToken(lower, "tr"):
		return "220.7"
	case hasCodeToken(lower, "hor"):
		return "155.6"
	}
	return ""
}

func hasCodeToken(lower, code string) bool {
	tokens := strings.FieldsFunc(lower, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	})
	for _, token := range tokens {
		if token == code {
			return true
		}
	}
	return false
}

// sectionOfName detects an explicit hole section in a file name, either from a
// numeric size (295.3 / 220.7 / 155.6) or from a survey section code.
func sectionOfName(lower string) string {
	if match := sectionPattern.FindString(lower); match != "" {
		return strings.ReplaceAll(match, ",", ".")
	}
	return sectionCodeOf(lower)
}

func runOfName(name string) string {
	if match := auditRunPattern.FindStringSubmatch(name); match != nil {
		return match[1]
	}
	if match := gluedRunPattern.FindStringSubmatch(name); match != nil {
		return match[1]
	}
	return ""
}

func runFolderFromRel(rel string) string {
	parts := strings.Split(rel, "/")
	for i := len(parts) - 2; i >= 0; i-- {
		if isRunFolder(parts[i]) {
			return parts[i]
		}
	}
	return ""
}

// detectRunSections associates every detected run with the hole section named
// by its run-scoped files, so run-less КНБК / Survey files match the right run.
func detectRunSections(files []wellFile) map[string]string {
	sections := make(map[string]string, len(files))
	for _, file := range files {
		run := file.run
		if run == "" {
			run = runOfName(file.base)
		}
		if run == "" {
			run = runFolderFromRel(file.rel)
		}
		if run == "" {
			continue
		}
		if _, ok := sections[run]; ok {
			continue
		}
		if section := sectionOfName(file.lower); section != "" {
			sections[run] = section
		}
	}
	return sections
}
