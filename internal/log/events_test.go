package log

import (
	"strings"
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{440 * time.Microsecond, "<1ms"},
		{812 * time.Millisecond, "812ms"},
		{3200 * time.Millisecond, "3.2s"},
		{72 * time.Second, "1m12s"},
	}
	for _, tc := range cases {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestChatEventLinesPlainAndRich(t *testing.T) {
	fixed := time.Date(2026, 12, 20, 16, 4, 12, 0, time.Local)
	startEv := ChatStartEvent{
		Time: fixed, RequestID: "req_abc123", Requested: "high",
		Provider: "munito", Model: "deepseek-v4.1-flash",
		Stream: true, Messages: 24, Tools: 12, Think: "high", Account: "dev",
	}
	usageEv := ChatUsageEvent{
		Time: fixed.Add(3200 * time.Millisecond), RequestID: "req_abc123",
		Provider: "munito", Model: "deepseek-v4.1-flash", Account: "dev",
		In: 48213, Cached: 41000, Out: 1204, Duration: 3200 * time.Millisecond,
	}
	fbEv := ChatFallbackEvent{
		Time: fixed.Add(812 * time.Millisecond), RequestID: "req_abc123",
		From: "munito/deepseek-v4.1-flash", Reason: "429 retryable error", To: "crown/glm-5.3",
	}
	errEv := ChatErrorEvent{
		Time: fixed.Add(812 * time.Millisecond), RequestID: "req_abc123",
		Status: 429, Provider: "munito", Model: "deepseek-v4.1-flash",
		Duration: 812 * time.Millisecond,
		Message:  "rate limit with Bearer sk-secret12345678901234567890 " + strings.Repeat("x", 220),
	}

	SetRichOutput(false)
	defer SetRichOutput(false)

	startPlain := FormatChatStart(startEv)
	usagePlain := FormatChatUsage(usageEv)
	fbPlain := FormatChatFallback(fbEv)
	errPlain := FormatChatError(errEv)

	marker := RequestMarker("req_abc123")
	for _, line := range []string{startPlain, usagePlain, fbPlain, errPlain} {
		if !strings.HasPrefix(line, "[16:04:") || !strings.Contains(line, marker) {
			t.Errorf("missing clock/correlated marker %q in %q", marker, line)
		}
		if strings.Contains(line, "\x1b[") {
			t.Errorf("ANSI leaked in plain mode: %q", line)
		}
	}
	for _, want := range []string{"high -> munito/deepseek-v4.1-flash", "STREAM", "24 MSG", "12 TOOL", "THINK:high", "ACC:dev"} {
		if !strings.Contains(startPlain, want) {
			t.Errorf("start line missing %q: %q", want, startPlain)
		}
	}
	for _, want := range []string{"IN 48213 (CACHE 41000)", "OUT 1204", "3.2s"} {
		if !strings.Contains(usagePlain, want) {
			t.Errorf("usage line missing %q: %q", want, usagePlain)
		}
	}
	for _, want := range []string{"munito/deepseek-v4.1-flash", "429 retryable error", "-> crown/glm-5.3"} {
		if !strings.Contains(fbPlain, want) {
			t.Errorf("fallback line missing %q: %q", want, fbPlain)
		}
	}
	if strings.Contains(errPlain, "sk-secret") || !strings.Contains(errPlain, "ERROR 429") || !strings.Contains(errPlain, "812ms") || !strings.HasSuffix(errPlain, "…") {
		t.Errorf("error line should redact secrets, show status/duration, and truncate: %q", errPlain)
	}

	SetRichOutput(true)
	startRich := FormatChatStart(startEv)
	if !strings.Contains(startRich, "▶") || !strings.Contains(startRich, "→") || !strings.Contains(startRich, "munito/deepseek-v4.1-flash") {
		t.Errorf("rich start line unexpected: %q", startRich)
	}
	SetRichOutput(false)

	boot := FormatBootSummary(BootSummaryEvent{
		Time: fixed, Version: "1.5.0", Addr: "127.0.0.1:20130",
		Providers: 4, Connections: 7, VaultOn: true, CatalogSync: "2026-12-20 10:32",
	})
	for _, want := range []string{"Niner v1.5.0", "127.0.0.1:20130", "4 providers (7 active)", "vault:on", "catalog:2026-12-20 10:32"} {
		if !strings.Contains(boot, want) {
			t.Errorf("boot summary missing %q: %q", want, boot)
		}
	}
}
