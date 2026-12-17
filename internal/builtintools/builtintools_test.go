package builtintools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseModelSuffix(t *testing.T) {
	cases := []struct {
		in        string
		wantBase  string
		wantTrig  bool
		wantTools int
	}{
		{"free/gpt-4o:online", "free/gpt-4o", true, 0},
		{"free/gpt-4o:SEARCH", "free/gpt-4o", true, 0},
		{"free/gpt-4o:clock", "free/gpt-4o", true, 1},
		{"free/gpt-4o", "free/gpt-4o", false, 0},
	}
	for _, tc := range cases {
		base, tools, trig := ParseModelSuffix(tc.in)
		if base != tc.wantBase || trig != tc.wantTrig || len(tools) != tc.wantTools {
			t.Errorf("ParseModelSuffix(%q) = (%q, %v, %v), want (%q, len=%d, %v)",
				tc.in, base, tools, trig, tc.wantBase, tc.wantTools, tc.wantTrig)
		}
	}
}

func TestCalculate(t *testing.T) {
	res, err := ExecuteTool(context.Background(), DefaultConfig(), "calculate", `{"expression":"(10 + 5) * 2 + sqrt(144)"}`)
	if err != nil {
		t.Fatalf("calculate failed: %v", err)
	}
	if res != "42" {
		t.Fatalf("got %q, want 42", res)
	}
}

func TestWebSearchSearXNG(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("format") != "json" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]string{
				{"title": "Niner Gateway", "url": "https://example.com/niner", "content": "Fast Go AI gateway"},
			},
		})
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.SearXNGURL = srv.URL
	res, err := ExecuteTool(context.Background(), cfg, "web_search", `{"query":"niner"}`)
	if err != nil {
		t.Fatalf("web_search failed: %v", err)
	}
	if !strings.Contains(res, "Niner Gateway") || !strings.Contains(res, "https://example.com/niner") {
		t.Fatalf("unexpected search result: %s", res)
	}
}

func TestExecuteLoop_AutoFallbackToBridge(t *testing.T) {
	var calls atomic.Int32
	caller := func(_ context.Context, reqBody []byte) (int, []byte, error) {
		n := calls.Add(1)
		if n == 1 {
			return http.StatusBadRequest, []byte(`{"error":"tools parameter is unsupported"}`), nil
		}
		if n == 2 {
			return http.StatusOK, []byte(`{"choices":[{"message":{"role":"assistant","content":"<tool_call>{\"name\":\"calculate\",\"arguments\":{\"expression\":\"6*7\"}}</tool_call>"}}]}`), nil
		}
		if !strings.Contains(string(reqBody), "42") {
			t.Errorf("expected tool result 42 in 3rd call, got %s", string(reqBody))
		}
		return http.StatusOK, []byte(`{"choices":[{"message":{"role":"assistant","content":"The answer is 42."}}]}`), nil
	}

	status, resp, err := ExecuteLoop(
		context.Background(),
		DefaultConfig(),
		ModeAuto,
		[]string{"calculate"},
		[]byte(`{"model":"free-ai","messages":[{"role":"user","content":"6*7?"}]}`),
		caller,
	)
	if err != nil || status != http.StatusOK {
		t.Fatalf("ExecuteLoop failed: status=%d err=%v", status, err)
	}
	if !strings.Contains(string(resp), "The answer is 42.") {
		t.Fatalf("unexpected final resp: %s", string(resp))
	}
}

func TestNormalizeConfig_SystemPrompt(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SystemPromptEnabled = true
	cfg.SystemPrompt = "  You are a concise assistant.  "
	norm := NormalizeConfig(cfg)
	if !norm.SystemPromptEnabled {
		t.Fatal("expected SystemPromptEnabled to stay true")
	}
	if norm.SystemPrompt != "You are a concise assistant." {
		t.Fatalf("got %q, want trimmed prompt", norm.SystemPrompt)
	}
}

func TestNormalizeConfig_PromptGuardAndPresets(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PromptGuardEnabled = true
	cfg.SystemPromptPrefix = "  PREFIX  "
	cfg.SystemPromptSuffix = "  SUFFIX  "
	cfg.ActivePromptPreset = "  Default  "
	cfg.PromptPresets = []PromptPreset{
		{Name: "   ", Prefix: "ignored"},
		{Name: " Default ", Prefix: " p1 ", Suffix: " s1 "},
		{Name: "Default", Prefix: " p2 ", Suffix: " s2 "},
	}
	norm := NormalizeConfig(cfg)
	if !norm.PromptGuardEnabled {
		t.Fatal("expected PromptGuardEnabled to stay true")
	}
	if norm.SystemPromptPrefix != "PREFIX" || norm.SystemPromptSuffix != "SUFFIX" || norm.ActivePromptPreset != "Default" {
		t.Fatalf("unexpected trimmed fields: %+v", norm)
	}
	if len(norm.PromptPresets) != 1 || norm.PromptPresets[0].Name != "Default" || norm.PromptPresets[0].Prefix != "p2" || norm.PromptPresets[0].Suffix != "s2" {
		t.Fatalf("unexpected normalized presets: %+v", norm.PromptPresets)
	}
}
