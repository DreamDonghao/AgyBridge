package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agybridge/internal/storage"
)

func TestExistingInstallation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGYBRIDGE_DATA", dir)
	path := filepath.Join(dir, "config.json")
	const saved = `{"Settings":{"Model":"legacy","Timeout":300,"Concurrency":4,"Aliases":{"short":"legacy"},"Proxy":{"Mode":"direct"}},"Key":"sk-legacy","Salt":"salt","Hash":"existing"}`
	if err := os.WriteFile(path, []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method, path, key string
		status            int
	}{
		{"GET", "/", "", 200},
		{"GET", "/admin/api/session", "", 200},
		{"GET", "/admin/api/logs", "", 401},
		{"GET", "/v1/models", "", 401},
		{"POST", "/v1/chat/completions", "sk-legacy", 400},
	} {
		req := httptest.NewRequest(test.method, test.path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-AgyBridge", "1")
		if test.key != "" {
			req.Header.Set("Authorization", "Bearer "+test.key)
		}
		out := httptest.NewRecorder()
		app.ServeHTTP(out, req)
		if out.Code != test.status {
			t.Errorf("%s: got %d want %d", test.path, out.Code, test.status)
		}
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New("override")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.service.Key() != "override" {
		t.Fatal("environment key ignored")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != saved {
		t.Fatal("existing config changed")
	}
	summary, err := reopened.history.Summary()
	if err != nil {
		t.Fatal(err)
	}
	logs := summary["logs"].([]storage.Entry)
	if len(logs) != 1 || logs[0].Status != http.StatusBadRequest {
		t.Fatalf("unexpected history: %v", logs)
	}
}
