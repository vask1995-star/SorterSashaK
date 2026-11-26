package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type wellFile struct {
	rel   string
	base  string
	lower string
}

var (
	sectionPattern  = regexp.MustCompile(`(295[.,]3|220[.,]7|155[.,]6)`)
	auditRunPattern = regexp.MustCompile(`(?i)(?:run|рейс)[._\s-]+(\d{2,4})`)
)

func scanWellFiles(root string) []wellFile {
	var files []wellFile
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		files = append(files, wellFile{rel: rel, base: entry.Name(), lower: strings.ToLower(rel)})
		return nil
	})
	return files
}

func detectSection(files []wellFile) string {
	counts := map[string]int{}
	for _, file := range files {
		for _, match := range sectionPattern.FindAllString(file.lower, -1) {
			counts[strings.ReplaceAll(match, ",", ".")]++
		}
	}
	best, bestCount := "", 0
	for section, count := range counts {
		if count > bestCount || (count == bestCount && section > best) {
			best, bestCount = section, count
		}
	}
	return best
}

func detectRuns(root string) []string {
	seen := map[string]struct{}{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != root && isRunFolder(entry.Name()) {
				seen[entry.Name()] = struct{}{}
			}
			return nil
		}
		if run := auditRunPattern.FindStringSubmatch(entry.Name()); run != nil {
			seen[run[1]] = struct{}{}
		}
		if match := gluedRunPattern.FindStringSubmatch(entry.Name()); match != nil {
			seen[match[1]] = struct{}{}
		}
		return nil
	})
	runs := make([]string, 0, len(seen))
	for run := range seen {
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool {
		left, leftErr := strconv.Atoi(runs[i])
		right, rightErr := strconv.Atoi(runs[j])
		if leftErr == nil && rightErr == nil {
			return left < right
		}
		return runs[i] < runs[j]
	})
	return runs
}

func isRunFolder(name string) bool {
	if len(name) < 2 || len(name) > 4 {
		return false
	}
	_, err := strconv.Atoi(name)
	return err == nil
}

func padOfWell(well string) string {
	if idx := strings.Index(well, "-"); idx > 0 {
		return well[:idx]
	}
	return ""
}

// CollectIncomingFiles lists candidate queued documents in the Sorter folder.
func CollectIncomingFiles(root string) []string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			name := strings.ToUpper(entry.Name())
			if strings.HasPrefix(name, "_PROCESSED") || name == "_DUPLICATES" || name == "_UNRESOLVED" {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, entry.Name())
		return nil
	})
	return files
}

// AuditTargets resolves a pad/well filter against discovered well directories.
func (d *Dispatcher) AuditTargets(pad, well string) []AuditTarget {
	active := make(map[string]struct{}, len(d.Rules.ActivePads))
	for _, p := range d.Rules.ActivePads {
		active[p] = struct{}{}
	}
	byDir := map[string]AuditTarget{}
	for key, dir := range d.WellsMap {
		targetPad := padOfWell(key)
		if targetPad == "" {
			continue
		}
		if well != "" && !sameWell(key, well) {
			continue
		}
		if pad != "" && targetPad != pad {
			continue
		}
		if pad == "" && well == "" {
			if _, ok := active[targetPad]; !ok {
				continue
			}
		}
		existing, found := byDir[dir]
		if !found || (strings.Contains(key, "-") && !strings.Contains(existing.Well, "-")) {
			byDir[dir] = AuditTarget{Pad: targetPad, Well: strings.ToUpper(key), Dir: dir}
		}
	}
	targets := make([]AuditTarget, 0, len(byDir))
	for _, target := range byDir {
		targets = append(targets, target)
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Pad == targets[j].Pad {
			return targets[i].Well < targets[j].Well
		}
		return targets[i].Pad < targets[j].Pad
	})
	return targets
}

func sameWell(left, right string) bool {
	return strings.EqualFold(left, right) ||
		strings.EqualFold(strings.ReplaceAll(left, "-", ""), strings.ReplaceAll(right, "-", ""))
}
