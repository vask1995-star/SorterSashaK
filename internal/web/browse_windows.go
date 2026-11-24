//go:build windows

package web

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

const folderPickerScript = `Add-Type -AssemblyName System.Windows.Forms; $f = New-Object System.Windows.Forms.FolderBrowserDialog; if($f.ShowDialog() -eq 'OK'){$f.SelectedPath}`

func pickFolder(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", folderPickerScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("не удалось открыть выбор папки: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
