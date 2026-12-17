package dashboard

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"niner/proxy/internal/builtintools"
	"niner/proxy/internal/handlerutil"
)

func (h *DashboardHandler) HandleGetBuiltInTools(w http.ResponseWriter, r *http.Request) {
	cfg := builtintools.LoadConfig(h.Repo)
	handlerutil.WriteJSON(w, http.StatusOK, cfg)
}

func (h *DashboardHandler) HandlePutBuiltInTools(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	defer func() { _ = r.Body.Close() }()

	var cfg builtintools.Config
	if err := json.Unmarshal(body, &cfg); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	norm := builtintools.NormalizeConfig(cfg)
	if err := builtintools.SaveConfig(h.Repo, norm); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, norm)
}

func (h *DashboardHandler) HandleTestBuiltInTool(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	defer func() { _ = r.Body.Close() }()

	var req struct {
		Tool       string `json:"tool"`
		Query      string `json:"query"`
		URL        string `json:"url"`
		Timezone   string `json:"timezone"`
		Expression string `json:"expression"`
		SearXNGURL string `json:"searxngUrl"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	cfg := builtintools.LoadConfig(h.Repo)
	if req.SearXNGURL != "" {
		cfg.SearXNGURL = req.SearXNGURL
	}

	argsMap := map[string]any{}
	switch req.Tool {
	case "web_search":
		argsMap["query"] = req.Query
	case "web_fetch":
		argsMap["url"] = req.URL
	case "get_current_time":
		argsMap["timezone"] = req.Timezone
	case "calculate":
		argsMap["expression"] = req.Expression
	default:
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":    false,
			"error": "unknown tool: " + req.Tool,
		})
		return
	}

	argsBytes, _ := json.Marshal(argsMap)
	start := time.Now()
	result, execErr := builtintools.ExecuteTool(r.Context(), cfg, req.Tool, string(argsBytes))
	durMs := time.Since(start).Milliseconds()

	if execErr != nil {
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"error":      execErr.Error(),
			"durationMs": durMs,
		})
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"result":     result,
		"durationMs": durMs,
	})
}
