package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"niner/proxy/internal/builtintools"
	"niner/proxy/internal/handlerutil"
	"niner/proxy/internal/log"
)

type builtInToolsCtxKey struct{}

type builtInToolsIntent struct {
	suffixTools     []string
	suffixTriggered bool
}

func withBuiltInToolsIntent(ctx context.Context, tools []string, triggered bool) context.Context {
	return context.WithValue(ctx, builtInToolsCtxKey{}, builtInToolsIntent{
		suffixTools:     tools,
		suffixTriggered: triggered,
	})
}

func getBuiltInToolsIntent(ctx context.Context) builtInToolsIntent {
	if v, ok := ctx.Value(builtInToolsCtxKey{}).(builtInToolsIntent); ok {
		return v
	}
	return builtInToolsIntent{}
}

func stripModelSuffixFromBody(body []byte, cleanModel string) []byte {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	m["model"] = cleanModel
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

type bufferedResponseWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func newBufferedResponseWriter() *bufferedResponseWriter {
	return &bufferedResponseWriter{
		header: make(http.Header),
		status: http.StatusOK,
	}
}

func (b *bufferedResponseWriter) Header() http.Header { return b.header }
func (b *bufferedResponseWriter) WriteHeader(code int) {
	b.status = code
}
func (b *bufferedResponseWriter) Write(p []byte) (int, error) {
	return b.buf.Write(p)
}

func (h *ChatHandler) providerPrefixForNode(providerID string) string {
	return ""
}

func (h *ChatHandler) handleSingleModelWithBuiltInTools(
	ctx context.Context,
	cw *committedResponseWriter,
	modelInfo *ModelInfo,
	upstreamJSON []byte,
	isStream bool,
	translateResponse bool,
	cfg builtintools.Config,
	mode builtintools.ToolMode,
	toolNames []string,
) bool {
	caller := func(callCtx context.Context, reqBody []byte) (int, []byte, error) {
		rec := newBufferedResponseWriter()
		recCW := newCommittedResponseWriter(rec)
		resErr := h.handleAccountFallback(
			callCtx,
			recCW,
			modelInfo.Provider,
			modelInfo.Model,
			modelInfo.ConnectionID,
			reqBody,
			false,
			translateResponse,
			"/v1/chat/completions",
		)
		if resErr != nil {
			var ue *upstreamError
			if errors.As(resErr, &ue) {
				return ue.StatusCode, ue.Body, nil
			}
			return http.StatusBadGateway, []byte(fmt.Sprintf(`{"error":{"message":%q}}`, resErr.Error())), nil
		}
		return rec.status, rec.buf.Bytes(), nil
	}

	status, respBytes, err := builtintools.ExecuteLoop(ctx, cfg, mode, toolNames, upstreamJSON, caller)
	if err != nil {
		log.Error("builtintools", "loop failed", "error", err)
		handlerutil.WriteJSONError(cw, http.StatusBadGateway, fmt.Sprintf("built-in tools error: %v", err))
		return true
	}
	builtintools.WriteOpenAIResponse(cw, status, respBytes, isStream)
	return true
}
