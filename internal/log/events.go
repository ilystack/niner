package log

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const maxUpstreamErrorLogLen = 180

var (
	reqColorDots  = []string{"🟢", "🔵", "🟡", "🟣", "🟠", "⚪"}
	inlineSecrets = regexp.MustCompile(`(?i)(bearer\s+[^\s"']+|sk-[a-z0-9_-]{8,}|aiza[a-z0-9_-]{16,}|ghp_[a-z0-9]{16,}|xox[baprs]-[a-z0-9-]{8,})`)
	multiSpace    = regexp.MustCompile(`\s+`)
)

// FormatDuration renders durations for operators: "<1ms", "812ms", "3.2s", "1m12s".
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Millisecond:
		return "<1ms"
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Round(time.Millisecond).Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		total := int(d.Round(time.Second).Seconds())
		m, s := total/60, total%60
		return fmt.Sprintf("%dm%ds", m, s)
	}
}

// TruncateMessage collapses whitespace, redacts inline secret-like tokens, and
// truncates safely at a UTF-8 rune boundary.
func TruncateMessage(s string, maxRunes int) string {
	if s == "" || maxRunes <= 0 {
		return ""
	}
	s = inlineSecrets.ReplaceAllString(s, "***")
	s = strings.TrimSpace(multiSpace.ReplaceAllString(s, " "))
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	b.WriteString("…")
	return b.String()
}

// RequestMarker returns a short correlation token that stays constant for one
// request ID. Uses colored dots on rich TTYs and "[xxxx]" otherwise.
func RequestMarker(reqID string) string {
	if reqID == "" {
		if EmojiEnabled() {
			return "⚪"
		}
		return "[----]"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(reqID))
	sum := h.Sum32()
	if EmojiEnabled() {
		return reqColorDots[int(sum)%len(reqColorDots)]
	}
	return fmt.Sprintf("[%04x]", sum&0xffff)
}

func targetLabel(provider, model string) string {
	if provider == "" {
		return model
	}
	if model == "" {
		return provider
	}
	return provider + "/" + model
}

func clockStamp(at time.Time) string {
	if at.IsZero() {
		at = time.Now()
	}
	return at.Format("15:04:05")
}

// ChatStartEvent describes the start of one upstream chat attempt.
// Never pass API keys, prompt text, or response bodies.
type ChatStartEvent struct {
	Time      time.Time
	RequestID string
	Requested string
	Provider  string
	Model     string
	Stream    bool
	Messages  int
	Tools     int
	Think     string
	Account   string
}

// FormatChatStart renders the correlated request start line.
func FormatChatStart(e ChatStartEvent) string {
	rich := EmojiEnabled()
	arrow := "->"
	tag := "START"
	if rich {
		arrow = "→"
		tag = "▶"
	}
	target := targetLabel(e.Provider, e.Model)
	route := target
	if e.Requested != "" && e.Requested != target && e.Requested != e.Model {
		route = e.Requested + " " + arrow + " " + target
	}
	parts := []string{route}
	if e.Stream {
		parts = append(parts, "STREAM")
	}
	if e.Messages > 0 {
		parts = append(parts, fmt.Sprintf("%d MSG", e.Messages))
	}
	if e.Tools > 0 {
		parts = append(parts, fmt.Sprintf("%d TOOL", e.Tools))
	}
	if e.Think != "" {
		parts = append(parts, "THINK:"+e.Think)
	}
	if e.Account != "" {
		parts = append(parts, "ACC:"+e.Account)
	}
	return fmt.Sprintf("[%s] %s %s %s", clockStamp(e.Time), RequestMarker(e.RequestID), tag, strings.Join(parts, " · "))
}

// ChatUsageEvent describes a completed chat turn's token usage and duration.
type ChatUsageEvent struct {
	Time      time.Time
	RequestID string
	Provider  string
	Model     string
	Account   string
	In        int
	Cached    int
	Out       int
	Duration  time.Duration
}

// FormatChatUsage renders the correlated usage summary line.
func FormatChatUsage(e ChatUsageEvent) string {
	rich := EmojiEnabled()
	tag := "USAGE"
	cachePrefix := "CACHE "
	if rich {
		tag = "📊"
		cachePrefix = "CACHE ↻"
	}
	inPart := fmt.Sprintf("IN %d", e.In)
	if e.Cached > 0 {
		inPart += fmt.Sprintf(" (%s%d)", cachePrefix, e.Cached)
	}
	parts := []string{inPart, fmt.Sprintf("OUT %d", e.Out), FormatDuration(e.Duration)}
	if e.Account != "" {
		parts = append(parts, "ACC:"+e.Account)
	}
	return fmt.Sprintf("[%s] %s %s %s", clockStamp(e.Time), RequestMarker(e.RequestID), tag, strings.Join(parts, " · "))
}

// ChatFallbackEvent describes moving from a failed model/member to the next.
type ChatFallbackEvent struct {
	Time      time.Time
	RequestID string
	From      string
	Reason    string
	To        string
}

// FormatChatFallback renders a correlated fallback hop line.
func FormatChatFallback(e ChatFallbackEvent) string {
	rich := EmojiEnabled()
	tag := "FALLBACK"
	arrow := "->"
	if rich {
		tag = "↪"
		arrow = "→"
	}
	reason := TruncateMessage(e.Reason, 80)
	if reason == "" {
		reason = "failed"
	}
	next := e.To
	if next == "" {
		next = "next"
	}
	return fmt.Sprintf("[%s] %s %s %s (%s) %s %s", clockStamp(e.Time), RequestMarker(e.RequestID), tag, e.From, reason, arrow, next)
}

// ChatErrorEvent describes a failed upstream attempt. Always emitted at Error level.
type ChatErrorEvent struct {
	Time      time.Time
	RequestID string
	Status    int
	Provider  string
	Model     string
	Duration  time.Duration
	Message   string
}

// FormatChatError renders a correlated error line with truncated upstream detail.
func FormatChatError(e ChatErrorEvent) string {
	rich := EmojiEnabled()
	tag := "ERROR"
	if rich {
		tag = "✗ ERROR"
	}
	if e.Status > 0 {
		tag = fmt.Sprintf("%s %d", tag, e.Status)
	}
	parts := []string{targetLabel(e.Provider, e.Model), FormatDuration(e.Duration)}
	if msg := TruncateMessage(e.Message, maxUpstreamErrorLogLen); msg != "" {
		parts = append(parts, msg)
	}
	line := fmt.Sprintf("[%s] %s %s · %s", clockStamp(e.Time), RequestMarker(e.RequestID), tag, strings.Join(parts, " · "))
	if ColorEnabled() {
		return levelColor[LevelError] + line + colorReset
	}
	return line
}

// BootSummaryEvent captures the single concise startup line.
type BootSummaryEvent struct {
	Time        time.Time
	Version     string
	Addr        string
	Providers   int
	Connections int
	VaultOn     bool
	CatalogSync string
}

// FormatBootSummary renders the single-line startup summary.
func FormatBootSummary(e BootSummaryEvent) string {
	vault := "off"
	if e.VaultOn {
		vault = "on"
	}
	catalog := e.CatalogSync
	if catalog == "" {
		catalog = "not synced"
	}
	parts := []string{
		"Niner v" + strings.TrimPrefix(e.Version, "v"),
		e.Addr,
		fmt.Sprintf("%d providers (%d active)", e.Providers, e.Connections),
		"vault:" + vault,
		"catalog:" + catalog,
	}
	if ColorEnabled() {
		return fmt.Sprintf("[%s] %sINF%s %s", clockStamp(e.Time), levelColor[LevelInfo], colorReset, strings.Join(parts, " · "))
	}
	return fmt.Sprintf("[%s] INF %s", clockStamp(e.Time), strings.Join(parts, " · "))
}

// LogChatStart emits a correlated chat start line at Info (and rich JSON if JSON mode).
func LogChatStart(e ChatStartEvent) {
	if !shouldLog(LevelInfo) {
		return
	}
	levelMu.RLock()
	jsonMode := isJSONFormat
	levelMu.RUnlock()
	if jsonMode {
		output(LevelInfo, "chat", "start",
			"req_id", e.RequestID, "requested", e.Requested, "provider", e.Provider, "model", e.Model,
			"stream", e.Stream, "messages", e.Messages, "tools", e.Tools, "think", e.Think, "account", e.Account)
		return
	}
	emitRaw(LevelInfo, FormatChatStart(e))
}

// LogChatUsage emits a correlated usage summary line at Info.
func LogChatUsage(e ChatUsageEvent) {
	if !shouldLog(LevelInfo) {
		return
	}
	levelMu.RLock()
	jsonMode := isJSONFormat
	levelMu.RUnlock()
	if jsonMode {
		output(LevelInfo, "usage", "done",
			"req_id", e.RequestID, "provider", e.Provider, "model", e.Model, "account", e.Account,
			"in", e.In, "cached", e.Cached, "out", e.Out, "duration", FormatDuration(e.Duration))
		return
	}
	emitRaw(LevelInfo, FormatChatUsage(e))
}

// LogChatFallback emits a correlated fallback hop line at Warn.
func LogChatFallback(e ChatFallbackEvent) {
	if !shouldLog(LevelWarn) {
		return
	}
	levelMu.RLock()
	jsonMode := isJSONFormat
	levelMu.RUnlock()
	if jsonMode {
		output(LevelWarn, "fallback", "switch",
			"req_id", e.RequestID, "from", e.From, "reason", TruncateMessage(e.Reason, 80), "to", e.To)
		return
	}
	emitRaw(LevelWarn, FormatChatFallback(e))
}

// LogChatError always emits a correlated error line at Error level.
func LogChatError(e ChatErrorEvent) {
	levelMu.RLock()
	jsonMode := isJSONFormat
	levelMu.RUnlock()
	if jsonMode {
		output(LevelError, "error", "upstream failed",
			"req_id", e.RequestID, "status", e.Status, "provider", e.Provider, "model", e.Model,
			"duration", FormatDuration(e.Duration), "error", TruncateMessage(e.Message, maxUpstreamErrorLogLen))
		return
	}
	emitRaw(LevelError, FormatChatError(e))
}

// LogBootSummary emits the single concise boot summary line at Info.
func LogBootSummary(e BootSummaryEvent) {
	if !shouldLog(LevelInfo) {
		return
	}
	levelMu.RLock()
	jsonMode := isJSONFormat
	levelMu.RUnlock()
	if jsonMode {
		output(LevelInfo, "boot", "ready",
			"version", e.Version, "addr", e.Addr, "providers", e.Providers,
			"connections", e.Connections, "vault", e.VaultOn, "catalog", e.CatalogSync)
		return
	}
	emitRaw(LevelInfo, FormatBootSummary(e))
}
