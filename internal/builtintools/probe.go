package builtintools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type ProbeResult struct {
	ToolSupport     string   `json:"toolSupport"`
	RecommendedMode ToolMode `json:"recommendedMode"`
}

// ProbeToolSupport tests whether an OpenAI-compatible or Anthropic-compatible
// upstream model supports native tool calling. When it does not (or ignores the
// tools parameter), it recommends ModePromptBridge so text-only models still work.
func ProbeToolSupport(ctx context.Context, client *http.Client, nodeType, baseURL, apiKey, modelID string) ProbeResult {
	if strings.TrimSpace(modelID) == "" || strings.TrimSpace(baseURL) == "" {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	if nodeType == "anthropic-compatible" {
		return probeAnthropicTools(probeCtx, client, baseURL, apiKey, modelID)
	}
	return probeOpenAITools(probeCtx, client, baseURL, apiKey, modelID)
}

func probeOpenAITools(ctx context.Context, client *http.Client, baseURL, apiKey, modelID string) ProbeResult {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	endpoint := base + "/chat/completions"
	if strings.HasSuffix(base, "/chat/completions") {
		endpoint = base
	}

	payload, _ := json.Marshal(map[string]any{
		"model": modelID,
		"messages": []map[string]string{
			{"role": "user", "content": "Call the get_current_time tool now."},
		},
		"tools":       OpenAIToolSchemas([]string{"get_current_time"}),
		"tool_choice": "auto",
		"max_tokens":  64,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				ToolCalls []any `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(body, &parsed) == nil && len(parsed.Choices) > 0 && len(parsed.Choices[0].Message.ToolCalls) > 0 {
		return ProbeResult{ToolSupport: "native", RecommendedMode: ModeNative}
	}
	return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
}

func probeAnthropicTools(ctx context.Context, client *http.Client, baseURL, apiKey, modelID string) ProbeResult {
	base := strings.TrimRight(strings.TrimSuffix(strings.TrimSpace(baseURL), "/messages"), "/")
	endpoint := base + "/messages"

	payload, _ := json.Marshal(map[string]any{
		"model":      modelID,
		"max_tokens": 64,
		"messages": []map[string]string{
			{"role": "user", "content": "Call the get_current_time tool now."},
		},
		"tools": AnthropicToolSchemas([]string{"get_current_time"}),
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if apiKey != "" {
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
		} `json:"content"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		for _, block := range parsed.Content {
			if block.Type == "tool_use" {
				return ProbeResult{ToolSupport: "native", RecommendedMode: ModeNative}
			}
		}
	}
	return ProbeResult{ToolSupport: "prompt_bridge", RecommendedMode: ModePromptBridge}
}
