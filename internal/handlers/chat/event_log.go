package chat

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"niner/proxy/internal/log"
	"niner/proxy/internal/middleware"
	"niner/proxy/internal/thinking"
	"niner/proxy/internal/translator"
)

func requestIDForLog(ctx context.Context) string {
	return middleware.GetRequestIDFromContext(ctx)
}

func accountLabelForLog(connName, connEmail, connID string) string {
	if s := strings.TrimSpace(connName); s != "" {
		return s
	}
	if s := strings.TrimSpace(connEmail); s != "" {
		if local, _, ok := strings.Cut(s, "@"); ok && local != "" {
			return local
		}
		return s
	}
	if len(connID) > 8 {
		return connID[:8]
	}
	return connID
}

// countRequestShape extracts only counts (messages/tools), never content.
func countRequestShape(body []byte) (messages, tools int) {
	if len(body) == 0 {
		return 0, 0
	}
	var shape struct {
		Messages []jsontext.Value `json:"messages"`
		Input    []jsontext.Value `json:"input"`
		Tools    []jsontext.Value `json:"tools"`
	}
	if err := json.Unmarshal(body, &shape); err != nil {
		return 0, 0
	}
	messages = len(shape.Messages)
	if messages == 0 {
		messages = len(shape.Input)
	}
	tools = len(shape.Tools)
	return messages, tools
}

func thinkLabelForLog(intent *thinking.Intent) string {
	if intent == nil {
		return ""
	}
	switch intent.Mode {
	case thinking.ModeLevel:
		return intent.Level
	case thinking.ModeBudget:
		if intent.Budget > 0 {
			return fmt.Sprintf("%d", intent.Budget)
		}
		return "on"
	case thinking.ModeAuto:
		return "auto"
	default:
		return ""
	}
}

func logChatStart(ctx context.Context, requested, provider, model string, isStream bool, body []byte, intent *thinking.Intent, connName, connEmail, connID string) {
	reqID := requestIDForLog(ctx)
	if !log.InfoEnabled() {
		return
	}
	msgs, tools := countRequestShape(body)
	acc := accountLabelForLog(connName, connEmail, connID)
	log.LogChatStart(log.ChatStartEvent{
		Time:      time.Now(),
		RequestID: reqID,
		Requested: requested,
		Provider:  provider,
		Model:     model,
		Stream:    isStream,
		Messages:  msgs,
		Tools:     tools,
		Think:     thinkLabelForLog(intent),
		Account:   acc,
	})
	log.DebugCtx(ctx, "chat", "dispatch", "provider", provider, "model", model, "conn", connID)
}

func logChatUsage(ctx context.Context, info *UsageLogInfo, usage *translator.OpenAIUsage, latencyMs int64, metrics *streamMetrics) {
	if !log.InfoEnabled() {
		return
	}
	reqID := requestIDForLog(ctx)
	acc := accountLabelForLog(info.ConnName, info.ConnEmail, info.ConnectionID)
	cached := usage.GetCachedTokens()
	log.LogChatUsage(log.ChatUsageEvent{
		Time:      time.Now(),
		RequestID: reqID,
		Provider:  info.Provider,
		Model:     info.Model,
		Account:   acc,
		In:        usage.PromptTokens,
		Cached:    cached,
		Out:       usage.CompletionTokens,
		Duration:  time.Duration(latencyMs) * time.Millisecond,
	})
	var ttftMs int64
	if metrics != nil {
		ttftMs = metrics.TTFT
	}
	log.DebugCtx(ctx, "usage", "detail",
		"provider", info.Provider, "model", info.Model, "conn", info.ConnectionID, "connName", info.ConnName,
		"ttft_ms", ttftMs, "cache_creation", usage.CacheCreationInputTokens)
}

func logChatFallback(ctx context.Context, fromProvider, fromModel string, statusCode int, reason, toEntry string) {
	reqID := requestIDForLog(ctx)
	if statusCode > 0 && reason != "" {
		reason = fmt.Sprintf("%d %s", statusCode, reason)
	} else if statusCode > 0 {
		reason = fmt.Sprintf("%d", statusCode)
	}
	log.LogChatFallback(log.ChatFallbackEvent{
		Time:      time.Now(),
		RequestID: reqID,
		From:      fromProvider + "/" + fromModel,
		Reason:    reason,
		To:        toEntry,
	})
}

func logChatError(ctx context.Context, statusCode int, provider, model string, elapsed time.Duration, err error) {
	reqID := requestIDForLog(ctx)
	msg := ""
	var ue *upstreamError
	if errors.As(err, &ue) {
		if statusCode == 0 {
			statusCode = ue.StatusCode
		}
		if len(ue.Body) > 0 {
			msg = extractErrorText(ue.Body)
			if msg == "" {
				msg = string(ue.Body)
			}
		}
	}
	if msg == "" && err != nil {
		msg = err.Error()
	}
	log.LogChatError(log.ChatErrorEvent{
		Time:      time.Now(),
		RequestID: reqID,
		Status:    statusCode,
		Provider:  provider,
		Model:     model,
		Duration:  elapsed,
		Message:   msg,
	})
}

func nextComboEntry(models []string, currentIdx int) string {
	if currentIdx+1 < len(models) {
		return models[currentIdx+1]
	}
	return ""
}
