//go:build windows

package outlook

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/models"
)

var errNoOutlook = errors.New("Outlook не запущен — откройте приложение и повторите импорт")

const (
	mailClass   = 43 // olMail
	inboxFolder = 6  // olFolderInbox
)

type folderQuery struct {
	Folder string `json:"folder"`
	Days   int    `json:"days"`
	Unread bool   `json:"unread"`
}

type exportItem struct {
	ID   string `json:"id"`
	File string `json:"file"`
}

type exportQuery struct {
	Dest  string       `json:"dest"`
	Items []exportItem `json:"items"`
}

// FetchMatchingEmails copies rule-matching emails into destDir and marks them
// with the "Dispatched" category. Chatter without a rule match is left alone.
func FetchMatchingEmails(folderPath string, daysBack int, onlyUnread bool, destDir string, rules *models.RulesConfig) ([]models.DispatchResult, error) {
	folderPath = strings.TrimSpace(folderPath)
	if folderPath == "" {
		folderPath = defaultFolder
	}
	if daysBack <= 0 {
		daysBack = 3
	}
	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		return nil, errors.New("outlook: не указана входящая папка")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("outlook: создать %s: %w", destDir, err)
	}

	candidates, err := listCandidates(folderQuery{Folder: folderPath, Days: daysBack, Unread: onlyUnread})
	if err != nil {
		return nil, err
	}

	results := make([]models.DispatchResult, 0, len(candidates))
	items := make([]exportItem, 0, len(candidates))
	pending := make([]int, 0, len(candidates))
	used := map[string]bool{}

	for _, candidate := range candidates {
		matched, pad, well, category := ShouldImportEmail(candidate.Subject, candidate.Attachments, rules)
		if !matched {
			if pad != "" || well != "" {
				results = append(results, models.DispatchResult{
					FileName: msgFileName(candidate.Subject, len(results)+1),
					WellID:   joinIDs(pad, well),
					Status:   "SKIPPED",
					Message:  "нет правила в rules.json — письмо оставлено в Outlook",
				})
			}
			continue
		}
		name, err := uniqueName(destDir, msgFileName(candidate.Subject, len(results)+1), used)
		if err != nil {
			results = append(results, models.DispatchResult{
				FileName: msgFileName(candidate.Subject, len(results)+1),
				WellID:   joinIDs(pad, well),
				Status:   "ERROR",
				Message:  err.Error(),
			})
			continue
		}
		items = append(items, exportItem{ID: candidate.EntryID, File: name})
		pending = append(pending, len(results))
		results = append(results, models.DispatchResult{
			FileName:   name,
			WellID:     joinIDs(pad, well),
			TargetPath: filepath.Join(destDir, name),
			Status:     "MOVED",
			Message:    category,
		})
	}
	if len(items) == 0 {
		return results, nil
	}

	saved, err := exportEmails(destDir, items)
	if err != nil {
		for _, index := range pending {
			results[index].Status = "ERROR"
			results[index].Message = err.Error()
		}
		return results, nil
	}
	applySavedResults(results, items, pending, saved, destDir)
	return results, nil
}

func applySavedResults(results []models.DispatchResult, items []exportItem, pending []int, saved map[string]savedWire, destDir string) {
	for i, index := range pending {
		entry, ok := saved[items[i].ID]
		if !ok {
			results[index].Status = "ERROR"
			results[index].Message = "письмо не сохранено Outlook"
			continue
		}
		if entry.File != "" {
			results[index].FileName = entry.File
			results[index].TargetPath = filepath.Join(destDir, entry.File)
		}
		if entry.Error != "" {
			results[index].Status = "ERROR"
			results[index].Message = entry.Error
		}
	}
}

func listCandidates(query folderQuery) ([]models.OutlookCandidate, error) {
	output, err := runPowerShell(listScript, query)
	if err != nil {
		return nil, err
	}
	return decodeCandidates(output)
}

func exportEmails(destDir string, items []exportItem) (map[string]savedWire, error) {
	output, err := runPowerShell(exportScript, exportQuery{Dest: destDir, Items: items})
	if err != nil {
		return nil, err
	}
	entries, err := decodeSaved(output)
	if err != nil {
		return nil, err
	}
	saved := make(map[string]savedWire, len(items))
	for _, entry := range entries {
		if entry.ID != "" {
			saved[entry.ID] = entry
		}
	}
	return saved, nil
}

func runPowerShell(script string, payload any) ([]byte, error) {
	configPath, err := writeTempConfig(payload)
	if err != nil {
		return nil, err
	}
	defer os.Remove(configPath)

	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodeCommand(script))
	command.Env = append(os.Environ(), "OUTLOOK_CFG="+configPath)
	var stderr strings.Builder
	command.Stderr = &stderr

	output, err := command.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if isOutlookMissing(message) {
			return nil, errNoOutlook
		}
		if message != "" {
			return nil, fmt.Errorf("outlook: %s", message)
		}
		return nil, fmt.Errorf("outlook: powershell: %w", err)
	}
	return output, nil
}

func isOutlookMissing(message string) bool {
	lower := strings.ToLower(message)
	for _, marker := range []string{"getactiveobject", "0x800401e3", "operation unavailable"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
