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

const auditPerformRoot = "400_Perform Services/01 DD"

// auditScanDirs lists the only folders the checklist reads. Everything else is
// ignored so Nextcloud Virtual Files never starts a full well-tree download.
var auditScanDirs = []string{
	auditPerformRoot + "/02 ADI",
	auditPerformRoot + "/04 Actual BHA",
	auditPerformRoot + "/05 BHA reports",
	auditPerformRoot + "/06 Survey",
	auditPerformRoot + "/08 Bit records",
	auditPerformRoot + "/10 Drilling parameters & Slide Sheet",
	auditPerformRoot + "/13 Fishing diagrams",
	auditPerformRoot + "/16 Cheklist & HMS",
	auditPerformRoot + "/17 MPR - JPR/JPR",
	auditPerformRoot + "/17 MPR - JPR/MPR",
	"600_Complete Reports/02 EOWR/2 - FINAL REPORT",
}

// scanWellFiles lists the canonical audit subfolders and one level of numeric
// run folders. os.ReadDir only reads directory entries, so it stays fast on
// Nextcloud virtual folders and skips missing paths immediately.
func scanWellFiles(root string) []wellFile {
	files := make([]wellFile, 0, 48)
	for _, rel := range auditScanDirs {
		files = append(files, readAuditDir(root, rel)...)
	}
	return files
}

func readAuditDir(root, rel string) []wellFile {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	files := make([]wellFile, 0, len(entries))
	for _, entry := range entries {
		child := rel + "/" + entry.Name()
		if entry.IsDir() {
			if isRunFolder(entry.Name()) {
				files = append(files, readFlatDir(root, child)...)
			}
			continue
		}
		files = append(files, newWellFile(child, entry.Name()))
	}
	return files
}

func readFlatDir(root, rel string) []wellFile {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	files := make([]wellFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		files = append(files, newWellFile(rel+"/"+entry.Name(), entry.Name()))
	}
	return files
}

func newWellFile(rel, base string) wellFile {
	return wellFile{rel: rel, base: base, lower: strings.ToLower(rel)}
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
	for _, rel := range auditScanDirs {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				if isRunFolder(name) {
					seen[name] = struct{}{}
				}
				continue
			}
			if run := auditRunPattern.FindStringSubmatch(name); run != nil {
				seen[run[1]] = struct{}{}
			}
			if match := gluedRunPattern.FindStringSubmatch(name); match != nil {
				seen[match[1]] = struct{}{}
			}
		}
	}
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
