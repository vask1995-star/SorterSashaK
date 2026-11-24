//go:build !windows

package outlook

import (
	"errors"

	"drilling-dispatcher/internal/models"
)

// FetchMatchingEmails is unavailable outside Windows: it relies on Outlook COM.
func FetchMatchingEmails(folderPath string, daysBack int, onlyUnread bool, destDir string, rules *models.RulesConfig) ([]models.DispatchResult, error) {
	return nil, errors.New("outlook: импорт из Outlook доступен только в Windows")
}
