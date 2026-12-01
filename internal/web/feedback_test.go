package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeedbackEmptyList(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/dev-feedback", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty feedback: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestFeedbackCreateDefaultsAndDuplicate(t *testing.T) {
	srv, dir := newTestServer(t)
	body := `{"tab":"Главная","subtab":"Настройки","selector":"#run","element_text":"Запуск",` +
		`"comment":"  Проверить кириллицу  "}`
	var created FeedbackNote
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback", body, &created); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	if created.Kind != feedbackKindFix || created.Status != feedbackStatusOpen || created.Comment != "Проверить кириллицу" {
		t.Fatalf("defaults: %+v", created)
	}
	if !strings.HasPrefix(created.ID, "fb-") || created.CreatedAt == "" || created.Tab != "Главная" {
		t.Fatalf("generated fields: %+v", created)
	}
	if _, err := os.Stat(filepath.Join(dir, feedbackFile)); err != nil {
		t.Fatalf("feedback not persisted: %v", err)
	}

	var normalized FeedbackNote
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback",
		`{"comment":"Дополнение","kind":"addition","status":"DONE"}`, &normalized); code != http.StatusCreated {
		t.Fatalf("create normalized: %d", code)
	}
	if normalized.Kind != feedbackKindAddition || normalized.Status != feedbackStatusDone {
		t.Fatalf("normalization: %+v", normalized)
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback", `{"comment":"   "}`, nil); code != http.StatusBadRequest {
		t.Fatalf("empty comment: %d", code)
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback",
		`{"comment":"Плохой тип","kind":"other"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid kind: %d", code)
	}

	dup := `{"id":"dup-1","comment":"Первая"}`
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback", dup, nil); code != http.StatusCreated {
		t.Fatalf("create dup id: %d", code)
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback", dup, nil); code != http.StatusConflict {
		t.Fatalf("duplicate id: %d", code)
	}
}

func TestFeedbackPatchAndDelete(t *testing.T) {
	srv, _ := newTestServer(t)
	var created FeedbackNote
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback", `{"comment":"Исходный"}`, &created); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	path := "/api/dev-feedback/" + created.ID

	var updated FeedbackNote
	patch := `{"status":"done","kind":"addition","comment":"  Обновлено  "}`
	if code := doMethod(t, srv, http.MethodPatch, path, patch, &updated); code != http.StatusOK {
		t.Fatalf("patch: %d", code)
	}
	if updated.Status != feedbackStatusDone || updated.Kind != feedbackKindAddition || updated.Comment != "Обновлено" {
		t.Fatalf("patch result: %+v", updated)
	}

	invalid := map[string]string{
		"status":  `{"status":"closed"}`,
		"kind":    `{"kind":"other"}`,
		"comment": `{"comment":"   "}`,
	}
	for name, body := range invalid {
		if code := doMethod(t, srv, http.MethodPatch, path, body, nil); code != http.StatusBadRequest {
			t.Fatalf("invalid %s: %d", name, code)
		}
	}
	if code := doMethod(t, srv, http.MethodPatch, "/api/dev-feedback/missing",
		`{"status":"done"}`, nil); code != http.StatusNotFound {
		t.Fatalf("patch missing: %d", code)
	}
	if code := doMethod(t, srv, http.MethodPatch, "/api/dev-feedback/missing",
		`{"status":"closed"}`, nil); code != http.StatusNotFound {
		t.Fatalf("patch missing invalid: %d", code)
	}

	var deleted map[string]bool
	if code := doMethod(t, srv, http.MethodDelete, path, "", &deleted); code != http.StatusOK || !deleted["ok"] {
		t.Fatalf("delete: code=%d body=%+v", code, deleted)
	}
	if code := doMethod(t, srv, http.MethodDelete, path, "", nil); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
	if code := doMethod(t, srv, http.MethodPatch, path, `{"status":"done"}`, nil); code != http.StatusNotFound {
		t.Fatalf("patch deleted: %d", code)
	}
}

func doNoCSRF(t *testing.T, srv *Server, method, path, body string) int {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestFeedbackRequiresCSRF(t *testing.T) {
	srv, _ := newTestServer(t)
	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/api/dev-feedback", `{"comment":"без токена"}`},
		{http.MethodPatch, "/api/dev-feedback/any", `{"status":"done"}`},
		{http.MethodDelete, "/api/dev-feedback/any", ""},
	}
	for _, tc := range cases {
		if code := doNoCSRF(t, srv, tc.method, tc.path, tc.body); code != http.StatusForbidden {
			t.Fatalf("%s %s without CSRF: %d", tc.method, tc.path, code)
		}
	}
}

func TestFeedbackMethodNotAllowed(t *testing.T) {
	srv, _ := newTestServer(t)
	if code := doMethod(t, srv, http.MethodPut, "/api/dev-feedback", `{}`, nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("collection put: %d", code)
	}
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback/any", `{}`, nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("item post: %d", code)
	}
}

func TestFeedbackRoundTripPersistsJSON(t *testing.T) {
	srv, dir := newTestServer(t)
	var created FeedbackNote
	if code := doMethod(t, srv, http.MethodPost, "/api/dev-feedback",
		`{"tab":"Панель","comment":"Кириллица сохраняется"}`, &created); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	data, err := os.ReadFile(filepath.Join(dir, feedbackFile))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	var notes []FeedbackNote
	if err := json.Unmarshal(data, &notes); err != nil {
		t.Fatalf("parse file: %v", err)
	}
	if len(notes) != 1 || notes[0].Comment != "Кириллица сохраняется" || notes[0].Tab != "Панель" {
		t.Fatalf("persisted: %+v", notes)
	}
}
