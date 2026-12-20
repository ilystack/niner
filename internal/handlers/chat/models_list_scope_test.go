package chat

import (
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"niner/proxy/internal/db"
	"niner/proxy/internal/providers"
)

// modelsListResponse is the wire shape of GET /v1/models including the new
// mode/connections metadata.
type modelsListResponse struct {
	Object      string `json:"object"`
	Mode        string `json:"mode"`
	Connections int    `json:"connections"`
	Data        []struct {
		ID             string   `json:"id"`
		OwnedBy        string   `json:"owned_by"`
		ThinkingLevels []string `json:"thinking_levels"`
		ContextLength  int      `json:"context_length"`
	} `json:"data"`
	Models []struct {
		ID string `json:"id"`
	} `json:"models"`
}

func fetchModels(t *testing.T, h *ChatHandler, query string) modelsListResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/models"+query, nil)
	w := httptest.NewRecorder()
	h.HandleModels(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for %q, got %d: %s", query, w.Code, w.Body.String())
	}
	var resp modelsListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal %q: %v", query, err)
	}
	return resp
}

func (r modelsListResponse) ids() []string {
	out := make([]string, 0, len(r.Data))
	for _, m := range r.Data {
		out = append(out, m.ID)
	}
	return out
}

func (r modelsListResponse) idSet() map[string]bool {
	out := make(map[string]bool, len(r.Data))
	for _, m := range r.Data {
		out[m.ID] = true
	}
	return out
}

// TestHandleModels_DefaultModePreservesUpstreamCatalog proves the default
// request is untouched: with no connection rows the full static catalog is
// still dumped, so existing clients keep seeing every candidate model.
func TestHandleModels_DefaultModePreservesUpstreamCatalog(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	resp := fetchModels(t, h, "")

	if resp.Object != "list" {
		t.Errorf("object = %q, want %q", resp.Object, "list")
	}
	if resp.Mode != "all" {
		t.Errorf("mode = %q, want %q", resp.Mode, "all")
	}
	if len(resp.Data) == 0 {
		t.Fatal("expected the default mode to dump the static catalog")
	}
	// The whole point of the catalog dump: a provider with no connection and no
	// credentials still appears by id so clients can discover the prefix.
	joined := strings.Join(resp.ids(), "\n")
	if !strings.Contains(joined, "kiro/") {
		t.Errorf("default mode should still list unconnected kiro models, got:\n%s", firstLines(joined, 40))
	}
	// data and models stay the same slice — clients rely on the legacy key.
	if len(resp.Models) != len(resp.Data) {
		t.Errorf("models(%d) must mirror data(%d)", len(resp.Models), len(resp.Data))
	}
}

// TestHandleModels_ConnectedModeFreshInstall covers the reported confusion: a
// fresh install with zero connections. ?connected=1 must return only the
// noAuth subset, never the 1300-entry catalog.
func TestHandleModels_ConnectedModeFreshInstall(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	all := fetchModels(t, h, "")
	connected := fetchModels(t, h, "?connected=1")

	if connected.Mode != "connected" {
		t.Errorf("mode = %q, want %q", connected.Mode, "connected")
	}
	if connected.Connections != 0 {
		t.Errorf("connections = %d, want 0 on a fresh install", connected.Connections)
	}
	if len(connected.Data) >= len(all.Data) {
		t.Fatalf("connected mode (%d) must be a strict subset of the catalog (%d)",
			len(connected.Data), len(all.Data))
	}

	// Every returned model must belong to a noAuth provider.
	for _, m := range connected.Data {
		prefix := m.ID
		if idx := strings.Index(m.ID, "/"); idx >= 0 {
			prefix = m.ID[:idx]
		}
		if !providers.IsNoAuthProvider(prefix) {
			t.Errorf("connected mode listed %q whose provider is not noAuth", m.ID)
		}
	}
	// A known noAuth provider must survive, otherwise the filter is too tight.
	joined := strings.Join(connected.ids(), "\n")
	if !strings.Contains(joined, "oc/") {
		t.Errorf("expected noAuth opencode models in connected mode, got:\n%s", firstLines(joined, 20))
	}
}

// TestHandleModels_ConnectedModeIncludesActiveConnections verifies that a
// connected provider's models are listed even though it is not noAuth.
func TestHandleModels_ConnectedModeIncludesActiveConnections(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('conn-kiro-1', 'kiro', 'oauth', 'Kiro Account', 1, 1, '{"apiKey":"tok"}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		t.Fatalf("seed kiro: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	connected := fetchModels(t, h, "?connected=1")

	if connected.Connections < 1 {
		t.Errorf("connections = %d, want at least 1 with an active kiro row", connected.Connections)
	}
	joined := strings.Join(connected.ids(), "\n")
	if !strings.Contains(joined, "kr/") {
		t.Errorf("expected connected kiro models, got:\n%s", firstLines(joined, 20))
	}
	if strings.Contains(joined, "nvidia/") || strings.Contains(joined, "nv/") {
		t.Errorf("connected mode leaked an unconnected provider:\n%s", firstLines(joined, 20))
	}
}

// TestHandleModels_ConnectedModeExcludesInactiveConnections confirms an
// isActive=0 row is treated as unusable.
func TestHandleModels_ConnectedModeExcludesInactiveConnections(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('conn-kiro-off', 'kiro', 'oauth', 'Kiro Paused', 1, 0, '{"apiKey":"tok"}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		t.Fatalf("seed inactive kiro: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	connected := fetchModels(t, h, "?connected=1")
	joined := strings.Join(connected.ids(), "\n")
	if strings.Contains(joined, "kr/") {
		t.Errorf("inactive connection must not surface its provider:\n%s", firstLines(joined, 20))
	}
}

// TestHandleModels_ConnectedModeKeepsNoAuthAlongsideConnections covers the
// regression where one configured connection made every noAuth provider
// disappear from ?connected=1, even though the dashboard picker still offers
// them (it keeps noAuth providers selectable regardless of connections).
func TestHandleModels_ConnectedModeKeepsNoAuthAlongsideConnections(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('conn-kiro-1', 'kiro', 'oauth', 'Kiro Account', 1, 1, '{"apiKey":"tok"}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		t.Fatalf("seed kiro: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	ids := fetchModels(t, h, "?connected=1").idSet()

	if !ids["kr/auto"] && !hasPrefixID(ids, "kr/") {
		t.Error("connected mode dropped the active kiro connection")
	}
	if !hasPrefixID(ids, "oc/") {
		t.Errorf("connected mode dropped noAuth opencode models while a connection exists")
	}
	// An unconnected credentialed provider must still be excluded.
	if hasPrefixID(ids, "nv/") || hasPrefixID(ids, "nvidia/") {
		t.Error("connected mode leaked an unconnected credentialed provider")
	}
}

// TestHandleModels_ConnectedModeConnectionOwnsItsCatalog proves the noAuth
// pass does not re-publish a provider's static catalog behind the connection's
// back: a connection pinning enabledModels must keep the list narrowed.
func TestHandleModels_ConnectedModeConnectionOwnsItsCatalog(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('conn-oc-1', 'opencode', 'api_key', 'OpenCode', 1, 1, '{"apiKey":"public","enabledModels":["big-pickle"]}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		t.Fatalf("seed opencode: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	ids := fetchModels(t, h, "?connected=1").idSet()

	if !ids["oc/big-pickle"] {
		t.Error("connected mode dropped the pinned enabledModel of an active connection")
	}
	if ids["oc/jev-1.13-free"] {
		t.Error("noAuth pass re-published the static catalog over a connection's enabledModels")
	}
}

// hasPrefixID reports whether any published id starts with prefix.
func hasPrefixID(ids map[string]bool, prefix string) bool {
	for id := range ids {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// TestHandleModels_AllModeForcesCatalogWithConnections proves ?all=1 dumps the
// catalog even when connections exist, so discovery stays available.
func TestHandleModels_AllModeForcesCatalogWithConnections(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('conn-cx-1', 'codex', 'oauth', 'Codex', 1, 1, '{"apiKey":"tok"}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		t.Fatalf("seed codex: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	connected := fetchModels(t, h, "?connected=1")
	all := fetchModels(t, h, "?all=1")

	if all.Mode != "catalog" {
		t.Errorf("mode = %q, want %q", all.Mode, "catalog")
	}
	if len(all.Data) <= len(connected.Data) {
		t.Errorf("?all=1 (%d models) must exceed ?connected=1 (%d models)",
			len(all.Data), len(connected.Data))
	}
	joined := strings.Join(all.ids(), "\n")
	if !strings.Contains(joined, "kiro/") {
		t.Errorf("?all=1 should include unconnected kiro models, got:\n%s", firstLines(joined, 40))
	}
}

// TestHandleModels_ConnectedModeKeepsConnectedCustomModels makes sure the
// custom-model path honours the connected filter.
func TestHandleModels_ConnectedModeKeepsConnectedCustomModels(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='customModels'`); err != nil {
		t.Fatalf("delete customs: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('conn-cx-1', 'codex', 'oauth', 'Codex', 1, 1, '{"prefix":"cx","apiKey":"tok"}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`); err != nil {
		t.Fatalf("seed codex: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO kv (scope, key, value) VALUES ('customModels', 'cx|my-custom|llm', ?)`,
		`{"providerAlias":"cx","id":"my-custom","type":"llm","name":"my-custom"}`); err != nil {
		t.Fatalf("seed custom cx: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO kv (scope, key, value) VALUES ('customModels', 'nvidia|ghost-model|llm', ?)`,
		`{"providerAlias":"nvidia","id":"ghost-model","type":"llm","name":"ghost-model"}`); err != nil {
		t.Fatalf("seed custom ghost: %v", err)
	}

	h := NewChatHandler(db.NewRepo(database))
	joined := strings.Join(fetchModels(t, h, "?connected=1").ids(), "\n")
	if !strings.Contains(joined, "cx/my-custom") {
		t.Errorf("expected cx/my-custom in connected mode, got:\n%s", firstLines(joined, 20))
	}
	if strings.Contains(joined, "ghost-model") {
		t.Errorf("connected mode leaked a custom model for an unconnected provider:\n%s",
			firstLines(joined, 20))
	}
}

// TestHandleModels_DisabledModelsStillWin makes sure the pre-existing
// disabledModels KV scope keeps filtering in every mode.
func TestHandleModels_DisabledModelsStillWin(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("delete connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM kv WHERE scope='disabledModels'`); err != nil {
		t.Fatalf("delete disabled: %v", err)
	}

	// Prove the model is listed before it is disabled, otherwise the
	// assertions below pass with the filter removed.
	h := NewChatHandler(db.NewRepo(database))
	queries := []string{"", "?connected=1", "?all=1"}
	for _, query := range queries {
		if !fetchModels(t, h, query).idSet()["oc/jev-1.13-free"] {
			t.Fatalf("query %q did not list the enabled model", query)
		}
	}

	if _, err := database.Exec(`INSERT INTO kv (scope, key, value) VALUES ('disabledModels', 'oc', ?)`,
		`["jev-1.13-free"]`); err != nil {
		t.Fatalf("seed disabled: %v", err)
	}

	for _, query := range queries {
		if fetchModels(t, h, query).idSet()["oc/jev-1.13-free"] {
			t.Errorf("query %q listed a disabled model", query)
		}
	}
}

func TestModelsListModeFromQuery(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  ModelsListMode
	}{
		{"explicit added", "?added=1", modeListAdded},
		{"absent params select automatic mode", "", modeListDefault},
		{"explicit connected narrows", "?connected=1", modeListConnected},
		{"connected accepts true", "?connected=true", modeListConnected},
		{"connected accepts yes", "?connected=yes", modeListConnected},
		{"explicit all forces catalog", "?all=1", modeListCatalog},
		{"all accepts true", "?all=true", modeListCatalog},
		{"connected wins over all", "?all=1&connected=1", modeListConnected},
		{"valueless all is ignored", "?all", modeListDefault},
		{"unknown value is ignored", "?connected=maybe", modeListDefault},
		{"unrelated params ignored", "?limit=10", modeListDefault},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/models"+tt.query, nil)
			if got := modelsListModeFromQuery(req); got != tt.want {
				t.Errorf("modelsListModeFromQuery(%q) = %v, want %v", tt.query, got, tt.want)
			}
		})
	}
}

func TestIsUsableProvider(t *testing.T) {
	usable := map[string]bool{"codex": true, "opencode": true}
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{"directly connected", "codex", true},
		{"noAuth provider", "opencode", true},
		{"known noAuth by alias", "oc", true},
		{"absent provider", "kiro", false},
		{"empty id", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isUsableProvider(tt.id, usable); got != tt.want {
				t.Errorf("isUsableProvider(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}

// firstLines trims a long joined id dump so failure output stays readable.
func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[:n], "\n") + "\n... (truncated)"
}

func TestCodexAstraCatalog(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	catalog := fetchModels(t, NewChatHandler(db.NewRepo(database)), "?all=1")
	ids := catalog.idSet()
	if !ids["cx/gpt-6.3-astra"] || !ids["cx/gpt-6.3-astra[1m]"] || ids["cx/gpt-daybreak-blue-latest"] {
		t.Fatal("expected both Codex Astra 6.3 variants and no Daybreak")
	}
	windows := map[string]int{"cx/gpt-6.3-astra": 272000, "cx/gpt-6.3-astra[1m]": 872000}
	for _, m := range catalog.Data {
		if want, ok := windows[m.ID]; ok {
			if m.ContextLength != want {
				t.Errorf("%s: context length %d, want %d", m.ID, m.ContextLength, want)
			}
			if !slices.Equal(m.ThinkingLevels, []string{"low", "medium", "high", "xhigh", "max"}) {
				t.Errorf("%s: unexpected thinking levels %v", m.ID, m.ThinkingLevels)
			}
		}
	}
}

func TestHandleModels_AddedScopeAndDispatch(t *testing.T) {
	resetLiveCatalog(t)
	var catalogCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			catalogCalls.Add(1)
			var entries []map[string]string
			for i := range 500 {
				entries = append(entries, map[string]string{"id": fmt.Sprintf("live-only-%d", i)})
			}
			body, _ := json.Marshal(map[string]any{"data": entries})
			_, _ = w.Write(body)
		case "/v1/chat/completions":
			var body struct {
				Model string `json:"model"`
			}
			if err := json.UnmarshalRead(r.Body, &body); err != nil || body.Model != "live-only-0" {
				t.Errorf("upstream model = %q, decode error = %v", body.Model, err)
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"direct dispatch worked"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := database.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM providerConnections`)
	exec(`DELETE FROM combos`)
	exec(`DELETE FROM kv WHERE scope IN ('customModels', 'disabledModels', 'modelAliases')`)
	exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		('added-nous', 'nous', 'apikey', 'Nous', 1, 1, ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z'),
		('added-inactive', 'nvidia', 'apikey', 'Inactive', 1, 0, '{}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`,
		fmt.Sprintf(`{"apiKey":"tok","baseUrl":%q}`, upstream.URL+"/v1/chat/completions"))
	h := NewChatHandler(db.NewRepo(database))
	h.Client = upstream.Client()

	if got := fetchModels(t, h, "?added=1"); got.Mode != "added" || len(got.Data) != 0 || catalogCalls.Load() != 0 {
		t.Fatalf("explicit added before configuration: mode=%s models=%d fetches=%d", got.Mode, len(got.Data), catalogCalls.Load())
	}
	exec(`INSERT INTO kv (scope, key, value) VALUES
		('customModels','nous|picked|llm','{"providerAlias":"nous","id":"picked","type":"llm","contextWindow":123456}'),
		('customModels','nous|disabled|llm','{"providerAlias":"nous","id":"disabled","type":"llm"}'),
		('customModels','nvidia|inactive|llm','{"providerAlias":"nvidia","id":"inactive","type":"llm"}'),
		('customModels','opencode|no-connection|llm','{"providerAlias":"opencode","id":"no-connection","type":"llm"}'),
		('disabledModels','nous','["disabled"]'),
		('modelAliases','operator-alias','"nous/live-only-0"'),
		('modelAliases','disabled-alias','"nous/disabled"'),
		('modelAliases','inactive-alias','"nvidia/inactive"')`)
	exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES
		('added-combo', 'operator-combo', 'llm', '["nous/picked"]', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`)

	for _, query := range []string{"", "?added=1"} {
		got := fetchModels(t, h, query)
		ids := got.ids()
		slices.Sort(ids)
		if got.Mode != "added" || !slices.Equal(ids, []string{"nous/picked", "operator-alias", "operator-combo"}) {
			t.Fatalf("%q: mode=%s models=%v", query, got.Mode, ids)
		}
		for _, item := range got.Data {
			if item.ID == "nous/picked" && item.ContextLength != 123456 {
				t.Errorf("custom context length = %d", item.ContextLength)
			}
		}
	}
	if got := catalogCalls.Load(); got != 0 {
		t.Errorf("added mode issued %d upstream catalog requests", got)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(
		`{"model":"nous/live-only-0","messages":[{"role":"user","content":"hi"}]}`))
	w := httptest.NewRecorder()
	h.HandleChatCompletions(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "direct dispatch worked") {
		t.Fatalf("direct dispatch returned %d: %s", w.Code, w.Body.String())
	}

	if got := fetchModels(t, h, "?all=1"); got.Mode != "catalog" || !got.idSet()["cx/gpt-6.3-astra"] {
		t.Errorf("explicit catalog: mode=%s models=%d", got.Mode, len(got.Data))
	}
	if got := fetchModels(t, h, "?connected=1"); got.Mode != "connected" || !got.idSet()["nous/live-only-499"] {
		t.Errorf("connected live catalog: mode=%s models=%d", got.Mode, len(got.Data))
	}
	exec(`DELETE FROM kv WHERE scope = 'customModels'`)
	exec(`DELETE FROM combos`)
	if got := fetchModels(t, h, ""); got.Mode != "all" || !got.idSet()["nous/live-only-499"] {
		t.Errorf("legacy fallback: mode=%s models=%d", got.Mode, len(got.Data))
	}
}
