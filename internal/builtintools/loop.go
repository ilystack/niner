package builtintools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

type UpstreamCaller func(ctx context.Context, reqBody []byte) (statusCode int, respBody []byte, err error)

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func ExecuteLoop(
	ctx context.Context,
	cfg Config,
	mode ToolMode,
	toolNames []string,
	originalBody []byte,
	caller UpstreamCaller,
) (int, []byte, error) {
	if len(toolNames) == 0 {
		return caller(ctx, originalBody)
	}
	if mode == ModePromptBridge {
		return executePromptBridgeLoop(ctx, cfg, toolNames, originalBody, caller)
	}
	status, resp, err := executeNativeLoop(ctx, cfg, toolNames, originalBody, mode == ModeAuto, caller)
	if err != nil {
		return status, resp, err
	}
	if mode == ModeAuto && shouldFallbackToBridge(status, resp) {
		return executePromptBridgeLoop(ctx, cfg, toolNames, originalBody, caller)
	}
	return status, resp, nil
}

func shouldFallbackToBridge(status int, resp []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(string(resp))
	return strings.Contains(lower, "tool") || strings.Contains(lower, "function") || strings.Contains(lower, "unsupported")
}

func executeNativeLoop(
	ctx context.Context,
	cfg Config,
	toolNames []string,
	originalBody []byte,
	allowBridgeFallback bool,
	caller UpstreamCaller,
) (int, []byte, error) {
	var reqMap map[string]any
	if err := json.Unmarshal(originalBody, &reqMap); err != nil {
		return 0, nil, err
	}
	reqMap["stream"] = false

	// Merge built-in tool schemas without duplicating client-supplied tools.
	existingTools, _ := reqMap["tools"].([]any)
	existingNames := map[string]bool{}
	for _, t := range existingTools {
		if m, ok := t.(map[string]any); ok {
			if fn, ok := m["function"].(map[string]any); ok {
				if name, ok := fn["name"].(string); ok {
					existingNames[name] = true
				}
			}
		}
	}
	mergedTools := append([]any(nil), existingTools...)
	for _, schema := range OpenAIToolSchemas(toolNames) {
		fn, _ := schema["function"].(map[string]any)
		name, _ := fn["name"].(string)
		if !existingNames[name] {
			mergedTools = append(mergedTools, schema)
		}
	}
	reqMap["tools"] = mergedTools
	if _, ok := reqMap["tool_choice"]; !ok {
		reqMap["tool_choice"] = "auto"
	}

	maxIter := cfg.MaxIterations
	if maxIter < 1 {
		maxIter = 4
	}

	for iter := 0; iter < maxIter; iter++ {
		reqBytes, err := json.Marshal(reqMap)
		if err != nil {
			return 0, nil, err
		}
		status, respBytes, err := caller(ctx, reqBytes)
		if err != nil {
			return status, respBytes, err
		}
		if status != http.StatusOK {
			if iter == 0 && allowBridgeFallback && shouldFallbackToBridge(status, respBytes) {
				return status, respBytes, nil
			}
			return status, respBytes, nil
		}

		var parsed struct {
			Choices []struct {
				Message struct {
					Role      string           `json:"role"`
					Content   any              `json:"content"`
					ToolCalls []openAIToolCall `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
			return status, respBytes, nil
		}

		msg := parsed.Choices[0].Message
		var builtInCalls []openAIToolCall
		for _, tc := range msg.ToolCalls {
			if IsBuiltInTool(tc.Function.Name) {
				builtInCalls = append(builtInCalls, tc)
			}
		}
		if len(builtInCalls) == 0 {
			return status, respBytes, nil
		}

		// Execute built-in tool calls in parallel.
		results := executeCallsParallel(ctx, cfg, builtInCalls)

		messages, _ := reqMap["messages"].([]any)
		assistantMsg := map[string]any{
			"role":       "assistant",
			"content":    msg.Content,
			"tool_calls": msg.ToolCalls,
		}
		messages = append(messages, assistantMsg)
		for i, tc := range builtInCalls {
			messages = append(messages, map[string]any{
				"role":         "tool",
				"tool_call_id": tc.ID,
				"name":         tc.Function.Name,
				"content":      results[i],
			})
		}
		reqMap["messages"] = messages
	}

	reqBytes, _ := json.Marshal(reqMap)
	return caller(ctx, reqBytes)
}

var bridgeToolCallRe = regexp.MustCompile(`(?s)<tool_call>\s*(\{.*?\})\s*</tool_call>`)

func executePromptBridgeLoop(
	ctx context.Context,
	cfg Config,
	toolNames []string,
	originalBody []byte,
	caller UpstreamCaller,
) (int, []byte, error) {
	var reqMap map[string]any
	if err := json.Unmarshal(originalBody, &reqMap); err != nil {
		return 0, nil, err
	}
	reqMap["stream"] = false
	delete(reqMap, "tools")
	delete(reqMap, "tool_choice")

	sysPrompt := buildBridgeSystemPrompt(toolNames)
	messages, _ := reqMap["messages"].([]any)
	messages = append([]any{map[string]any{
		"role":    "system",
		"content": sysPrompt,
	}}, messages...)
	reqMap["messages"] = messages

	maxIter := cfg.MaxIterations
	if maxIter < 1 {
		maxIter = 4
	}

	for iter := 0; iter < maxIter; iter++ {
		reqBytes, err := json.Marshal(reqMap)
		if err != nil {
			return 0, nil, err
		}
		status, respBytes, err := caller(ctx, reqBytes)
		if err != nil || status != http.StatusOK {
			return status, respBytes, err
		}

		var rawResp map[string]any
		if err := json.Unmarshal(respBytes, &rawResp); err != nil {
			return status, respBytes, nil
		}
		choices, _ := rawResp["choices"].([]any)
		if len(choices) == 0 {
			return status, respBytes, nil
		}
		firstChoice, _ := choices[0].(map[string]any)
		message, _ := firstChoice["message"].(map[string]any)
		content, _ := message["content"].(string)

		matches := bridgeToolCallRe.FindAllStringSubmatch(content, -1)
		if len(matches) == 0 {
			return status, respBytes, nil
		}

		var calls []openAIToolCall
		for idx, m := range matches {
			var callObj struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if json.Unmarshal([]byte(m[1]), &callObj) == nil && IsBuiltInTool(callObj.Name) {
				var tc openAIToolCall
				tc.ID = fmt.Sprintf("bridge_%d_%d", iter, idx)
				tc.Type = "function"
				tc.Function.Name = callObj.Name
				tc.Function.Arguments = string(callObj.Arguments)
				calls = append(calls, tc)
			}
		}

		if len(calls) == 0 {
			clean := strings.TrimSpace(bridgeToolCallRe.ReplaceAllString(content, ""))
			message["content"] = clean
			out, _ := json.Marshal(rawResp)
			return status, out, nil
		}

		results := executeCallsParallel(ctx, cfg, calls)
		var resultBlock strings.Builder
		for i, tc := range calls {
			fmt.Fprintf(&resultBlock, "<tool_result name=%q>\n%s\n</tool_result>\n", tc.Function.Name, results[i])
		}
		resultBlock.WriteString("Now answer the user's question directly and accurately based on the tool results above, without outputting <tool_call> tags.")

		msgs, _ := reqMap["messages"].([]any)
		msgs = append(msgs,
			map[string]any{"role": "assistant", "content": content},
			map[string]any{"role": "user", "content": resultBlock.String()},
		)
		reqMap["messages"] = msgs
	}

	reqBytes, _ := json.Marshal(reqMap)
	status, respBytes, err := caller(ctx, reqBytes)
	if err == nil && status == http.StatusOK {
		var rawResp map[string]any
		if json.Unmarshal(respBytes, &rawResp) == nil {
			if choices, ok := rawResp["choices"].([]any); ok && len(choices) > 0 {
				if firstChoice, ok := choices[0].(map[string]any); ok {
					if msg, ok := firstChoice["message"].(map[string]any); ok {
						if content, ok := msg["content"].(string); ok {
							msg["content"] = strings.TrimSpace(bridgeToolCallRe.ReplaceAllString(content, ""))
							if out, mErr := json.Marshal(rawResp); mErr == nil {
								return status, out, nil
							}
						}
					}
				}
			}
		}
	}
	return status, respBytes, err
}

func buildBridgeSystemPrompt(toolNames []string) string {
	var sb strings.Builder
	sb.WriteString("You have access to the following real-time built-in tools:\n")
	for _, name := range toolNames {
		if def, ok := toolDefs[name]; ok {
			paramsBytes, _ := json.Marshal(def.Parameters)
			fmt.Fprintf(&sb, "- %s: %s Parameters: %s\n", def.Name, def.Description, string(paramsBytes))
		}
	}
	sb.WriteString("\nWhen you need real-time data, web search, page content, or exact math, output ONLY a tool call in this exact format:\n")
	sb.WriteString(`<tool_call>{"name":"TOOL_NAME","arguments":{...}}</tool_call>`)
	sb.WriteString("\nWhen you already have enough information, answer the user directly in plain text without any <tool_call> tags.")
	return sb.String()
}

func executeCallsParallel(ctx context.Context, cfg Config, calls []openAIToolCall) []string {
	results := make([]string, len(calls))
	var wg sync.WaitGroup
	for i, tc := range calls {
		wg.Add(1)
		go func(idx int, call openAIToolCall) {
			defer wg.Done()
			res, err := ExecuteTool(ctx, cfg, call.Function.Name, call.Function.Arguments)
			if err != nil {
				results[idx] = "Tool error: " + err.Error()
				return
			}
			results[idx] = res
		}(i, tc)
	}
	wg.Wait()
	return results
}

// WriteOpenAIResponse writes either a standard JSON response or converts a
// completed OpenAI chat completion JSON into SSE chunks when isStream is true.
func WriteOpenAIResponse(w http.ResponseWriter, statusCode int, respBytes []byte, isStream bool) {
	if !isStream || statusCode != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write(respBytes)
		return
	}

	var parsed struct {
		ID      string `json:"id"`
		Created int64  `json:"created"`
		Model   string `json:"model"`
		Choices []struct {
			Index        int    `json:"index"`
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role      string           `json:"role"`
				Content   string           `json:"content"`
				ToolCalls []openAIToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write(respBytes)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	id := parsed.ID
	if id == "" {
		id = fmt.Sprintf("chatcmpl-niner-%d", time.Now().UnixNano())
	}
	created := parsed.Created
	if created == 0 {
		created = time.Now().Unix()
	}
	choice := parsed.Choices[0]
	finishReason := choice.FinishReason
	if finishReason == "" {
		finishReason = "stop"
	}

	writeChunk := func(delta map[string]any, reason any) {
		chunk := map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   parsed.Model,
			"choices": []map[string]any{
				{
					"index":         choice.Index,
					"delta":         delta,
					"finish_reason": reason,
				},
			},
		}
		b, _ := json.Marshal(chunk)
		var buf bytes.Buffer
		buf.WriteString("data: ")
		buf.Write(b)
		buf.WriteString("\n\n")
		_, _ = w.Write(buf.Bytes())
		if flusher != nil {
			flusher.Flush()
		}
	}

	writeChunk(map[string]any{"role": "assistant"}, nil)
	if choice.Message.Content != "" {
		writeChunk(map[string]any{"content": choice.Message.Content}, nil)
	}
	if len(choice.Message.ToolCalls) > 0 {
		writeChunk(map[string]any{"tool_calls": choice.Message.ToolCalls}, nil)
	}
	writeChunk(map[string]any{}, finishReason)
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
	if flusher != nil {
		flusher.Flush()
	}
}
