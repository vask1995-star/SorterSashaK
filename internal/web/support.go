package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"drilling-dispatcher/internal/parser"
)

const maxBodyBytes = 1 << 20

var errIncomingDir = errors.New("укажите существующую входящую папку")

var (
	errAuditMethod = errors.New("требуется GET")
	errAuditRoot   = errors.New("укажите базовый каталог скважин")
)

// resolveDataDir prefers the executable folder, but falls back to the working
// directory while running from `go run` (binary lives in a temporary go-build dir).
func resolveDataDir() string {
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	exe, err := os.Executable()
	if err != nil {
		return wd
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	if isGoRunDir(dir) {
		return wd
	}
	if _, err := os.Stat(filepath.Join(dir, "rules.json")); err == nil {
		return dir
	}
	return wd
}

func isGoRunDir(dir string) bool {
	lower := strings.ToLower(dir)
	return strings.Contains(lower, "go-build") && strings.Contains(lower, strings.ToLower(os.TempDir()))
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes)).Decode(dst); err != nil {
		return errors.New("некорректное тело запроса: " + err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func requirePOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, errors.New("требуется POST"))
		return false
	}
	return true
}

func resolveRuleFolder(sub, fileName string) string {
	sub = strings.TrimSpace(sub)
	if sub == "" || sub == "_UNCLASSIFIED" {
		return ""
	}
	run := parser.ExtractRun(fileName)
	segments := strings.Split(sub, "/")
	kept := make([]string, 0, len(segments))
	for _, segment := range segments {
		if strings.Contains(segment, "{run}") {
			if run == "" {
				continue
			}
			segment = strings.ReplaceAll(segment, "{run}", run)
		}
		if segment = strings.TrimSpace(segment); segment != "" {
			kept = append(kept, segment)
		}
	}
	return strings.Join(kept, "/")
}

func normalizeRuleKeywords(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func normalizeRuleExtensions(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item = strings.ToLower(strings.TrimSpace(item))
		item = strings.TrimLeft(item, ".")
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func appendKeyword(existing []string, keyword string) []string {
	for _, item := range existing {
		if strings.EqualFold(strings.TrimSpace(item), keyword) {
			return existing
		}
	}
	return append(existing, keyword)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
