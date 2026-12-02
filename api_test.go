package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func newTestServer(t *testing.T) (*server, func()) {
	t.Helper()
	dir := t.TempDir()
	cfg := config{
		Timezone:  "Asia/Jakarta",
		DataDir:   dir,
		DBPath:    filepath.Join(dir, "app.db"),
		UploadDir: filepath.Join(dir, "uploads"),
		AdminUser: "admin",
		AdminPass: "admin123",
	}
	s, err := openStore(cfg, "test-secret")
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	return &server{store: s}, func() { _ = s.db.Close() }
}

func doRequest(t *testing.T, srv http.Handler, method, target string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Host = "localhost:3000"
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-PK", "1")
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestEmptyListsSerializeAsArraysAndAllowCreateCandidate(t *testing.T) {
	srv, cleanup := newTestServer(t)
	defer cleanup()

	loginRec := doRequest(t, srv, http.MethodPost, "/api/admin/login", map[string]string{
		"username": "admin",
		"password": "admin123",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200 (%s)", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()

	// Hapus semua calon, pengumuman, dan audit log agar benar-benar kosong.
	for _, table := range []string{"ballots", "candidates", "announcements", "audit_log"} {
		if _, err := srv.store.db.Exec("DELETE FROM " + table); err != nil {
			t.Fatalf("delete %s: %v", table, err)
		}
	}

	adminRec := doRequest(t, srv, http.MethodGet, "/api/admin/state", nil, cookies...)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin state status = %d, want 200", adminRec.Code)
	}

	var adminRaw map[string]json.RawMessage
	if err := json.Unmarshal(adminRec.Body.Bytes(), &adminRaw); err != nil {
		t.Fatalf("unmarshal admin state: %v", err)
	}
	for _, field := range []string{"candidates", "announcements", "tally", "audit"} {
		if got := string(bytes.TrimSpace(adminRaw[field])); got != "[]" {
			t.Fatalf("admin state field %q = %s, want []", field, got)
		}
	}

	publicRec := doRequest(t, srv, http.MethodGet, "/api/public/state", nil)
	if publicRec.Code != http.StatusOK {
		t.Fatalf("public state status = %d, want 200", publicRec.Code)
	}
	var publicRaw map[string]json.RawMessage
	if err := json.Unmarshal(publicRec.Body.Bytes(), &publicRaw); err != nil {
		t.Fatalf("unmarshal public state: %v", err)
	}
	for _, field := range []string{"candidates", "announcements", "display_announcements"} {
		if got := string(bytes.TrimSpace(publicRaw[field])); got != "[]" {
			t.Fatalf("public state field %q = %s, want []", field, got)
		}
	}

	createRec := doRequest(t, srv, http.MethodPost, "/api/admin/candidates", map[string]any{
		"name":    "Calon Baru",
		"tagline": "Maju bersama",
		"active":  true,
	}, cookies...)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create candidate status = %d, want 201 (%s)", createRec.Code, createRec.Body.String())
	}

	afterRec := doRequest(t, srv, http.MethodGet, "/api/admin/state", nil, cookies...)
	if afterRec.Code != http.StatusOK {
		t.Fatalf("admin state after create = %d, want 200", afterRec.Code)
	}
	var after struct {
		Candidates []Candidate `json:"candidates"`
	}
	if err := json.Unmarshal(afterRec.Body.Bytes(), &after); err != nil {
		t.Fatalf("unmarshal after: %v", err)
	}
	if len(after.Candidates) != 1 || after.Candidates[0].Name != "Calon Baru" {
		t.Fatalf("unexpected candidates after create: %+v", after.Candidates)
	}
}
