package middleware

import (
	"net/http"
	"strings"
	"time"

	"niner/proxy/internal/log"
)

// statusWriter wraps http.ResponseWriter to capture the status code
// and guard against duplicate WriteHeader calls.
type statusWriter struct {
	http.ResponseWriter
	status  int
	written bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.written {
		return
	}
	w.written = true
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Flush forwards to the underlying writer if it implements http.Flusher.
// Without this, SSE streaming handlers lose mid-stream flushing (and
// first-token latency) because the type assertion w.(http.Flusher) fails
// on the wrapped writer.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// isQuietPath reports whether path is a routine UI asset, health probe, or
// dashboard/internal API endpoint that should stay at DEBUG rather than INFO.
func isQuietPath(path string) bool {
	if strings.HasPrefix(path, "/api/") ||
		strings.HasPrefix(path, "/providers/") ||
		strings.HasPrefix(path, "/assets/") ||
		strings.HasPrefix(path, "/dashboard") ||
		path == "/favicon.ico" ||
		path == "/favicon.svg" ||
		path == "/icons.svg" ||
		path == "/health" ||
		path == "/healthz" ||
		path == "/ready" ||
		path == "/readyz" ||
		path == "/metrics" ||
		path == "/usage/stream" ||
		path == "/chat/completions" ||
		path == "/messages" ||
		path == "/responses" ||
		path == "/completions" {
		return true
	}
	return false
}

// RequestLogger returns a middleware that logs each HTTP request with
// method, path, status code, human-friendly duration, and request ID (in debug).
// Dashboard/internal API polling, health checks, and chat wire access lines
// drop to DEBUG because chat turns emit correlated operator event lines at INFO.
func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		start := time.Now()
		path := req.URL.Path
		for len(path) > 3 && path[:4] == "/v1/" {
			path = path[3:]
		}
		req.URL.Path = path
		reqID := GetRequestIDFromContext(req.Context())
		if reqID != "" {
			w.Header().Set("X-Request-ID", reqID)
		}
		ww := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(ww, req)

		msg := req.Method + " " + path
		durStr := log.FormatDuration(time.Since(start))

		switch {
		case ww.status >= 500:
			log.Error("request", msg, "status", ww.status, "duration", durStr, "id", reqID)
		case isQuietPath(path):
			log.Debug("request", msg, "status", ww.status, "duration", durStr, "id", reqID)
		case ww.status >= 400:
			log.Warn("request", msg, "status", ww.status, "duration", durStr, "id", reqID)
		default:
			log.Info("request", msg, "status", ww.status, "duration", durStr, "id", reqID)
		}
	})
}
