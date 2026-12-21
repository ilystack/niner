package chat

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"niner/proxy/internal/db"
	internalproxy "niner/proxy/internal/proxy"
)

const modelQuotaMessage = `All available accounts for model gemini-helium are cooling down, earliest available at <timestamp>; Daily limit: AI Studio GenerateContent returned HTTP 429, protocol error code 8: You exceeded your current quota, please check your plan and billing details.
* Quota exceeded for metric: generativelanguage.googleapis.com/example, limit: 50, model: gemini-helium, description: Generate content requests per user per day limit exceeded.
Please retry in 1h36m28s.`

func TestComboModelQuotaKeepsSiblingConnectionAvailable(t *testing.T) {
	for _, tc := range []struct {
		name, path   string
		status       int
		otherAccount bool
	}{
		{name: "chat", path: "/v1/chat/completions", status: 429},
		{name: "messages", path: "/v1/messages", status: 429},
		{name: "independent account", path: "/v1/chat/completions", status: 429, otherAccount: true},
		{name: "503 model quota", path: "/v1/chat/completions", status: 503, otherAccount: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var exhaustedHits, healthyHits atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode upstream request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch req.Model {
				case "gemini-helium":
					if r.Header.Get("Authorization") != "Bearer other-test-key" {
						exhaustedHits.Add(1)
						w.WriteHeader(tc.status)
						_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": modelQuotaMessage}})
						return
					}
				case "gemini-pro-latest":
					if tc.otherAccount {
						t.Error("sibling model called before trying the independent account")
					}
				default:
					t.Errorf("unexpected upstream model: %q", req.Model)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				healthyHits.Add(1)
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"healthy response"},"finish_reason":"stop"}]}`))
			}))
			defer upstream.Close()

			database, cleanup := setupChatTestDB(t)
			defer cleanup()
			dropSeededConn(t, database)
			const provider = "openai-compatible-chat-quota"
			data, _ := json.Marshal(map[string]string{"prefix": "quota", "baseUrl": upstream.URL + "/v1"})
			if _, err := database.Exec(`INSERT INTO providerNodes (id, type, name, data, createdAt, updatedAt)
				VALUES (?, 'openai-compatible', 'Quota test', ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, provider, string(data)); err != nil {
				t.Fatal(err)
			}
			repo := db.NewRepo(database)
			seedAvailabilityConnection(t, repo, "conn-quota", provider, 1, upstream.URL+"/v1")
			if tc.otherAccount {
				if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt)
					VALUES ('conn-other', ?, 'apikey', 'Independent account', 99, 1, '{"apiKey":"other-test-key"}', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, provider); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt)
				VALUES ('combo-quota', 'combo-quota', 'fallback', '["quota/gemini-helium","quota/gemini-pro-latest"]', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
				t.Fatal(err)
			}
			if err := repo.SetComboStrategy("combo-quota", db.ComboStrategy{Strategy: "fallback"}); err != nil {
				t.Fatal(err)
			}
			h := NewChatHandler(repo)
			for pass := int32(1); pass <= 2; pass++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(
					`{"model":"combo-quota","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))
				if tc.status == http.StatusServiceUnavailable {
					// Skip the transport's 503 retry delay to exercise the combo verdict.
					req = req.WithContext(internalproxy.WithSeatBudget(req.Context(), 1))
				}
				if tc.path == "/v1/messages" {
					h.HandleMessages(rec, req)
				} else {
					h.HandleChatCompletions(rec, req)
				}
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "healthy response") {
					t.Fatalf("request %d: got %d %s, want healthy response", pass, rec.Code, rec.Body)
				}
				if failed, healthy := exhaustedHits.Load(), healthyHits.Load(); failed != 1 || healthy != pass {
					t.Fatalf("request %d: upstream hits = (%d exhausted, %d healthy), want (1, %d)", pass, failed, healthy, pass)
				}
				conn, err := repo.GetProviderConnectionByID("conn-quota")
				if err != nil || conn == nil {
					t.Fatalf("get quota connection: %v", err)
				}
				if !db.ConnectionModelLockedData(conn.Data, "gemini-helium") {
					t.Error("missing model lock for gemini-helium")
				}
				if _, parked := db.ConnectionCooldownUntil(conn.Data); parked {
					t.Error("model quota parked the account")
				}
				if tc.otherAccount {
					if status, _ := db.ConnectionErrorStatus(conn.Data); status != tc.status {
						t.Errorf("recorded failure status = %d, want %d", status, tc.status)
					}
				}
			}
		})
	}
}

func TestComboLockRetryable_ModelQuotaExclusionScope(t *testing.T) {
	for _, tc := range []struct {
		name, message                          string
		status                                 int
		ignoreRateLimit, wantPark, wantExclude bool
	}{
		{name: "model quota", message: modelQuotaMessage, status: 429},
		{name: "account quota", message: "You exceeded your current quota, please check your plan and billing details.", status: 429, wantPark: true, wantExclude: true},
		{name: "account auth", message: "Invalid API key", status: 401, wantPark: true, wantExclude: true},
		{name: "flagged model quota", message: modelQuotaMessage, status: 429, ignoreRateLimit: true, wantExclude: true},
		{name: "flagged model quota 503", message: modelQuotaMessage, status: 503, ignoreRateLimit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database, cleanup := setupChatTestDB(t)
			defer cleanup()
			dropSeededConn(t, database)
			insertConnData(t, database, "conn-quota", 1, flagOnlyData(t, tc.ignoreRateLimit))
			h := NewChatHandler(db.NewRepo(database))

			body, _ := json.Marshal(map[string]any{"error": map[string]string{"message": tc.message}})
			exclusions := []string{"already-excluded"}
			h.comboLockRetryable(t.Context(), &exclusions, "conn-quota", "deepseek", "gemini-helium", &upstreamError{
				StatusCode: tc.status, Body: body,
			})
			want := "already-excluded"
			if tc.wantExclude {
				want += ",conn-quota"
			}
			if got := strings.Join(exclusions, ","); got != want {
				t.Errorf("exclusions = %q, want %q", got, want)
			}
			conn, err := h.Repo.GetProviderConnectionByID("conn-quota")
			if err != nil || conn == nil {
				t.Fatalf("get quota connection: %v", err)
			}
			if until, parked := db.ConnectionCooldownUntil(conn.Data); (parked && until.After(time.Now())) != tc.wantPark {
				t.Errorf("active account cooldown = %v, want %v", until, tc.wantPark)
			}
			if locked := db.ConnectionModelLockedData(conn.Data, "gemini-helium"); locked == tc.ignoreRateLimit {
				t.Errorf("model locked = %v, want %v", locked, !tc.ignoreRateLimit)
			}
		})
	}
}

func TestModelScopedError_NamedModelQuota(t *testing.T) {
	const metric = "Quota exceeded for metric: generate_content, limit: 50"
	for _, tc := range []struct {
		name, message string
		status        int
		want          bool
	}{
		{"aggregator", "All available accounts for model gemini-helium are cooling down", 429, true},
		{"aggregator without model", "All available accounts are cooling down", 429, false},
		{"aggregator without cooldown", "All available accounts for model gemini-helium are disabled", 429, false},
		{"aggregator other model", "All available accounts for model gemini-helium-preview are cooling down", 429, false},
		{"metric", metric + ", model: GEMINI-HELIUM, description: Generate content requests per user per day limit exceeded.", 429, true},
		{"metric without model", metric + ", description: Generate content requests per user per day limit exceeded.", 429, false},
		{"metric other model", metric + ", model: gemini-helium-preview", 429, false},
		{"daily limit with incidental model name", "Requested model gemini-helium. Generate content requests per user per day limit exceeded.", 429, false},
		{"generic billing", "You exceeded your current quota, please check your plan and billing details.", 429, false},
		{"auth takes precedence", "Invalid API key. " + metric + ", model: gemini-helium", 403, false},
		{"forbidden", metric + ", model: gemini-helium", 403, true},
		{"unavailable", metric + ", model: gemini-helium", 503, true},
		{"outside status gate", metric + ", model: gemini-helium", 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isModelScopedError(tc.status, tc.message, "gemini-helium"); got != tc.want {
				t.Errorf("isModelScopedError = %v, want %v", got, tc.want)
			}
		})
	}
}
