package chat

import (
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"niner/proxy/internal/db"
)

func TestHandleModels_DataModelsIdentical(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	h := NewChatHandler(db.NewRepo(database))

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	h.HandleModels(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data   []ModelInfoObject `json:"data"`
		Models []ModelInfoObject `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(resp.Data) == 0 {
		t.Fatalf("expected non-empty model list")
	}
	if !reflect.DeepEqual(resp.Data, resp.Models) {
		t.Errorf("data and models differ: %d vs %d entries", len(resp.Data), len(resp.Models))
	}
}

func TestHandleModels_StableKeyOrder(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	h := NewChatHandler(db.NewRepo(database))

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	var first string
	for i := 0; i < 25; i++ {
		w := httptest.NewRecorder()
		h.HandleModels(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		body := w.Body.String()
		if i == 0 {
			first = body
			continue
		}
		if body != first {
			t.Fatalf("response %d differs from the first: %q vs %q", i, body[:60], first[:60])
		}
	}
}

func BenchmarkHandleModels(b *testing.B) {
	database, cleanup := setupChatTestDB(b)
	defer cleanup()
	h := NewChatHandler(db.NewRepo(database))
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	h.HandleModels(w, req)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.HandleModels(w, req)
	}
}

func BenchmarkHandleModelsWithCombos(b *testing.B) {
	database, cleanup := setupChatTestDB(b)
	defer cleanup()
	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, isActive, data, createdAt, updatedAt) VALUES
		('deepseek-1', 'deepseek', 'apikey', 'DeepSeek', 1, '{}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		b.Fatal(err)
	}
	seedNestedListingCombos(b, db.NewRepo(database))
	h := NewChatHandler(db.NewRepo(database))
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	b.ReportAllocs()
	for b.Loop() {
		w := httptest.NewRecorder()
		h.HandleModels(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("models: status %d", w.Code)
		}
	}
}

func seedNestedListingCombos(t testing.TB, repo *db.Repo) {
	t.Helper()
	conn := repo.RawDB()
	for i := range 20 {
		name := fmt.Sprintf("listing-%d", i)
		seats := `["deepseek/deepseek-chat"]`
		if i > 0 {
			seats = fmt.Sprintf(`["listing-%d","deepseek/deepseek-chat"]`, i-1)
		}
		if _, err := conn.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt)
			VALUES (?, ?, 'llm', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, name, name, seats); err != nil {
			t.Fatalf("seed combo %s: %v", name, err)
		}
	}
}

func TestHandleModelsReusesComboListingQueries(t *testing.T) {
	database, _, cleanup := setupRequestReadsDB(t)
	defer cleanup()
	repo := db.NewRepo(database)
	seedNestedListingCombos(t, repo)
	h := NewChatHandler(repo)

	resetRequestReads()
	request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	h.HandleModels(w, request)
	if w.Code != http.StatusOK {
		t.Fatalf("models: status %d", w.Code)
	}
	if got := requestReadCount("combos"); got != 1 {
		t.Errorf("combo reads = %d, want one full listing", got)
	}
	if got := requestReadCount("allConnections"); got != 1 {
		t.Errorf("connection list reads = %d, want one", got)
	}
	var response struct {
		Data []ModelInfoObject `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, model := range response.Data {
		if model.ID == "listing-19" && model.Capabilities != nil && model.ContextLength != nil && model.Pricing != nil {
			return
		}
	}
	t.Fatal("nested combo lost its capabilities, context length, or pricing")
}
