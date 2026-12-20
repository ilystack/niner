package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"niner/proxy/internal/log"
)

func TestIsQuietPath(t *testing.T) {
	quietPaths := []string{
		"/providers/claude.png",
		"/providers/inference.dahl.global.png",
		"/assets/index.js",
		"/favicon.ico",
		"/favicon.svg",
		"/icons.svg",
		"/api/connections",
		"/api/provider-nodes",
		"/api/usage/stats",
		"/api/usage/stream",
		"/api/models/alias",
		"/api/models/meta",
		"/api/keys",
		"/api/combos",
		"/usage/stream",
		"/health",
		"/healthz",
		"/ready",
		"/api/tunnel/status",
		"/chat/completions",
		"/messages",
		"/responses",
	}

	for _, p := range quietPaths {
		if !isQuietPath(p) {
			t.Errorf("expected %s to be quiet path, got false", p)
		}
	}

	nonQuietPaths := []string{
		"/v1/models",
		"/models",
	}

	for _, p := range nonQuietPaths {
		if isQuietPath(p) {
			t.Errorf("expected %s NOT to be quiet path, got true", p)
		}
	}
}

func TestRequestLogger_DashboardPollingStaysDebug(t *testing.T) {
	prev := log.GetLevel()
	log.SetLevel(log.LevelInfo)
	defer log.SetLevel(prev)
	log.ClearConsoleLogs()
	defer log.ClearConsoleLogs()

	h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, p := range []string{"/api/models/alias", "/api/settings", "/health"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, p, nil))
	}
	for _, entry := range log.ConsoleEntries() {
		if entry.Level >= log.LevelInfo {
			t.Errorf("dashboard/health polling leaked at %s: %q", entry.Level, entry.Line)
		}
	}
}

func TestRequestLogger_ServesAndPassesThrough(t *testing.T) {
	called := false
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	loggedHandler := RequestLogger(dummyHandler)

	req := httptest.NewRequest("GET", "/v1/api/usage/stats", nil)
	rec := httptest.NewRecorder()

	loggedHandler.ServeHTTP(rec, req)

	if !called {
		t.Error("expected wrapped handler to be called")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if rec.Body.String() != "ok" {
		t.Errorf("expected body 'ok', got %q", rec.Body.String())
	}
}

func TestStatusWriter_FlushAndHeaderCases(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}

	// Flush forwards to recorder flusher
	sw.Flush()
	if !rec.Flushed {
		t.Error("expected rec to be flushed")
	}

	// Write without WriteHeader implicitly sets 200
	sw.Write([]byte("hello"))
	if sw.status != http.StatusOK {
		t.Errorf("expected status 200, got %d", sw.status)
	}

	// Second WriteHeader does not change status
	sw.WriteHeader(http.StatusBadRequest)
	if sw.status != http.StatusOK {
		t.Errorf("status should remain 200, got %d", sw.status)
	}
}
