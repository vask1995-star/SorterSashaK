package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"drilling-dispatcher/internal/models"
)

const csrfHeader = "X-CSRF-Token"

func newCSRFToken() string {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "fallback-token"
	}
	return hex.EncodeToString(buf[:])
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, errors.New("доступ запрещён: недопустимый Host"))
			return
		}
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			writeError(w, http.StatusForbidden, errors.New("доступ запрещён: cross-site запрос"))
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if !isAllowedOrigin(origin, r.Host) {
				writeError(w, http.StatusForbidden, errors.New("доступ запрещён: недопустимый Origin"))
				return
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			token := r.Header.Get(csrfHeader)
			if subtle.ConstantTimeCompare([]byte(token), []byte(s.csrfToken)) != 1 {
				writeError(w, http.StatusForbidden, errors.New("доступ запрещён: неверный CSRF-токен"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(hostPort string) bool {
	host := strings.TrimSpace(hostPort)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return strings.EqualFold(host, "127.0.0.1") ||
		strings.EqualFold(host, "localhost") ||
		host == "::1"
}

func isAllowedOrigin(origin, reqHost string) bool {
	if strings.EqualFold(origin, "null") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if !isLoopbackHost(u.Host) {
		return false
	}
	return strings.EqualFold(u.Host, reqHost)
}

func cloneRules(src *models.RulesConfig) *models.RulesConfig {
	if src == nil {
		return &models.RulesConfig{}
	}
	out := &models.RulesConfig{
		ActivePads:    append([]string(nil), src.ActivePads...),
		CategoryRules: make([]models.CategoryRule, len(src.CategoryRules)),
	}
	for i, r := range src.CategoryRules {
		r.Keywords = append([]string(nil), r.Keywords...)
		r.Extensions = append([]string(nil), r.Extensions...)
		out.CategoryRules[i] = r
	}
	return out
}

func cloneSettings(src *models.AppSettings) *models.AppSettings {
	if src == nil {
		return &models.AppSettings{}
	}
	cp := *src
	return &cp
}
