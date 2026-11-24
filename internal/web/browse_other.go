//go:build !windows

package web

import (
	"context"
	"errors"
)

func pickFolder(context.Context) (string, error) {
	return "", errors.New("выбор папки доступен только в Windows")
}
