package providers

import "math"

// ParseFeedTokenLimits reads only fields that explicitly describe context or
// output capacity. max_tokens is a request budget on some providers.
func ParseFeedTokenLimits(entry map[string]any) (contextWindow, maxOutput int) {
	contextKeys := []string{"context_length", "contextLength", "context_window", "contextWindow", "input_token_limit", "inputTokenLimit", "max_model_len", "maxModelLen", "n_ctx", "nCtx"}
	outputKeys := []string{"max_completion_tokens", "maxCompletionTokens", "max_output_tokens", "maxOutputTokens", "output_token_limit", "outputTokenLimit", "maxOutput"}
	fill := func(fields map[string]any) {
		if contextWindow == 0 {
			contextWindow = positiveFeedLimit(fields, contextKeys...)
		}
		if maxOutput == 0 {
			maxOutput = positiveFeedLimit(fields, outputKeys...)
		}
	}
	fill(entry)
	for _, key := range []string{"top_provider", "topProvider"} {
		top, _ := entry[key].(map[string]any)
		fill(top)
		limit, _ := top["limit"].(map[string]any)
		if contextWindow == 0 {
			contextWindow = positiveFeedLimit(limit, "context")
		}
		if maxOutput == 0 {
			maxOutput = positiveFeedLimit(limit, "output", "max_output")
		}
		fill(limit)
	}
	limit, _ := entry["limit"].(map[string]any)
	if contextWindow == 0 {
		contextWindow = positiveFeedLimit(limit, "context")
	}
	if maxOutput == 0 {
		maxOutput = positiveFeedLimit(limit, "output", "max_output")
	}
	fill(limit)
	return
}

func positiveFeedLimit(fields map[string]any, keys ...string) int {
	for _, key := range keys {
		switch value := fields[key].(type) {
		case int:
			if value > 0 {
				return value
			}
		case float64:
			if value > 0 && value < float64(math.MaxInt) && math.Trunc(value) == value {
				return int(value)
			}
		}
	}
	return 0
}
