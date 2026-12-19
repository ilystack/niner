package dashboard

import (
	"context"

	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleGetUsageProviders_ExcludesHidden(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := NewDashboardHandler(repo)

	// Include hidden providers and legacy connections left by older gateways.
	for _, s := range []struct{ id, provider, authType string }{
		{"c-openai", "openai", "apikey"},
		{"c-claude", "claude", "oauth"},
		{"c-bluesminds", "bluesminds", "apikey"},
		{"c-coqui", "coqui", "apikey"},
		{"c-retired", "opencode-acp", "none"},
		{"c-retired-alias", "mmf", "none"},
	} {
		if err := repo.CreateProviderConnection(context.Background(), s.id, s.provider, s.authType, s.id, "sk-"+s.provider); err != nil {
			t.Fatalf("seed %s: %v", s.provider, err)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage/providers", nil)

	h.HandleGetUsageProviders(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Providers []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	for _, p := range resp.Providers {
		if p.ID == "bluesminds" || p.ID == "coqui" {
			t.Errorf("hidden provider %s should be excluded from /api/usage/providers", p.ID)
		}
	}

	if len(resp.Providers) != 2 {
		t.Errorf("expected 2 visible providers, got %d (%+v)", len(resp.Providers), resp.Providers)
	}
}
