package builtintools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type ToolDef struct {
	Name        string
	Description string
	Parameters  map[string]any
}

var toolDefs = map[string]ToolDef{
	"web_search": {
		Name:        "web_search",
		Description: "Search the web for up-to-date information, news, documentation, or facts.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Search query keywords.",
				},
				"max_results": map[string]any{
					"type":        "integer",
					"description": "Maximum number of results to return (1-8, default 5).",
				},
			},
			"required": []string{"query"},
		},
	},
	"web_fetch": {
		Name:        "web_fetch",
		Description: "Fetch and extract readable text content from a public HTTP/HTTPS web page.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{
					"type":        "string",
					"description": "The full http:// or https:// URL to fetch.",
				},
				"max_chars": map[string]any{
					"type":        "integer",
					"description": "Maximum characters to return (default 6000, max 12000).",
				},
			},
			"required": []string{"url"},
		},
	},
	"get_current_time": {
		Name:        "get_current_time",
		Description: "Get the current real-time date, weekday, and time for a timezone.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"timezone": map[string]any{
					"type":        "string",
					"description": "IANA timezone name, e.g. Asia/Jakarta, UTC, America/New_York.",
				},
			},
		},
	},
	"calculate": {
		Name:        "calculate",
		Description: "Evaluate a mathematical expression accurately (supports +, -, *, /, %, ^, parentheses, sqrt, abs, round, floor, ceil, sin, cos, tan, log, ln, pi, e).",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"expression": map[string]any{
					"type":        "string",
					"description": "Mathematical expression to evaluate, e.g. (1250 * 0.11) + sqrt(144).",
				},
			},
			"required": []string{"expression"},
		},
	},
}

func IsBuiltInTool(name string) bool {
	_, ok := toolDefs[name]
	return ok
}

func OpenAIToolSchemas(names []string) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		def, ok := toolDefs[name]
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        def.Name,
				"description": def.Description,
				"parameters":  def.Parameters,
			},
		})
	}
	return out
}

func AnthropicToolSchemas(names []string) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		def, ok := toolDefs[name]
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"name":         def.Name,
			"description":  def.Description,
			"input_schema": def.Parameters,
		})
	}
	return out
}

func ExecuteTool(ctx context.Context, cfg Config, name string, argsJSON string) (string, error) {
	var args map[string]any
	if strings.TrimSpace(argsJSON) != "" {
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			args = map[string]any{}
		}
	}
	if args == nil {
		args = map[string]any{}
	}

	switch name {
	case "web_search":
		query, _ := args["query"].(string)
		maxRes := intArg(args["max_results"], 5)
		return execWebSearch(ctx, cfg.SearXNGURL, query, maxRes)
	case "web_fetch":
		rawURL, _ := args["url"].(string)
		maxChars := intArg(args["max_chars"], 6000)
		return execWebFetch(ctx, rawURL, maxChars)
	case "get_current_time":
		tz, _ := args["timezone"].(string)
		return execGetCurrentTime(tz)
	case "calculate":
		expr, _ := args["expression"].(string)
		return execCalculate(expr)
	default:
		return "", fmt.Errorf("unknown built-in tool: %s", name)
	}
}

func intArg(v any, def int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n
		}
	}
	return def
}

func execWebSearch(ctx context.Context, searxngURL, query string, maxResults int) (string, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return "", errors.New("query is required")
	}
	if maxResults < 1 {
		maxResults = 5
	} else if maxResults > 8 {
		maxResults = 8
	}

	if base := strings.TrimRight(strings.TrimSpace(searxngURL), "/"); base != "" {
		if out, err := searchSearXNG(ctx, base, q, maxResults); err == nil && out != "" {
			return out, nil
		}
	}

	if out, err := searchDuckDuckGo(ctx, q, maxResults); err == nil && out != "" {
		return out, nil
	}

	if strings.TrimSpace(searxngURL) == "" {
		return "", errors.New("web search returned no results (set SearXNG URL in Built-in Tools for reliable search)")
	}
	return "", errors.New("web search failed on both SearXNG and DuckDuckGo fallback")
}

func searchSearXNG(ctx context.Context, base, query string, maxResults int) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	endpoint := fmt.Sprintf("%s/search?q=%s&format=json", base, url.QueryEscape(query))
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "niner-gateway/1.0")

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("searxng status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	var parsed struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Results) == 0 {
		return "", errors.New("no searxng results")
	}

	var sb strings.Builder
	limit := min(maxResults, len(parsed.Results))
	for i := range limit {
		r := parsed.Results[i]
		fmt.Fprintf(&sb, "%d. %s\nURL: %s\n", i+1, strings.TrimSpace(r.Title), strings.TrimSpace(r.URL))
		if snippet := strings.TrimSpace(r.Content); snippet != "" {
			fmt.Fprintf(&sb, "Snippet: %s\n", snippet)
		}
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String()), nil
}

var (
	ddgLinkRe    = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	ddgSnippetRe = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>`)
)

func searchDuckDuckGo(ctx context.Context, query string, maxResults int) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	endpoint := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ddg status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	links := ddgLinkRe.FindAllStringSubmatch(string(body), maxResults)
	snippets := ddgSnippetRe.FindAllStringSubmatch(string(body), maxResults)
	if len(links) == 0 {
		return "", errors.New("no ddg results")
	}

	var sb strings.Builder
	for i, m := range links {
		rawHref := html.UnescapeString(m[1])
		if u, err := url.Parse(rawHref); err == nil {
			if uddg := u.Query().Get("uddg"); uddg != "" {
				rawHref = uddg
			}
		}
		title := stripHTML(m[2])
		fmt.Fprintf(&sb, "%d. %s\nURL: %s\n", i+1, title, rawHref)
		if i < len(snippets) {
			if snip := stripHTML(snippets[i][1]); snip != "" {
				fmt.Fprintf(&sb, "Snippet: %s\n", snip)
			}
		}
		sb.WriteByte('\n')
	}
	return strings.TrimSpace(sb.String()), nil
}

func execWebFetch(ctx context.Context, rawURL string, maxChars int) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", errors.New("invalid http/https URL")
	}
	if isPrivateHost(ctx, u.Hostname()) {
		return "", errors.New("access to private or local network addresses is blocked")
	}
	if maxChars < 200 {
		maxChars = 6000
	} else if maxChars > 12000 {
		maxChars = 12000
	}

	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	client := &http.Client{
		Timeout: 12 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if isPrivateHost(req.Context(), req.URL.Hostname()) {
				return errors.New("redirect to private address blocked")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; niner-gateway/1.0)")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("fetch failed with HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	text := stripHTML(string(body))
	if len(text) > maxChars {
		text = text[:maxChars] + "\n...[truncated]"
	}
	if text == "" {
		return "(empty page)", nil
	}
	return text, nil
}

func isPrivateHost(ctx context.Context, host string) bool {
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return false
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return true
		}
	}
	return false
}

var (
	scriptStyleRe = regexp.MustCompile(`(?is)<(script|style|noscript)[^>]*>.*?</(script|style|noscript)>`)
	htmlTagRe     = regexp.MustCompile(`(?is)<[^>]+>`)
	multiSpaceRe  = regexp.MustCompile(`\s+`)
)

func stripHTML(s string) string {
	s = scriptStyleRe.ReplaceAllString(s, " ")
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = multiSpaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func execGetCurrentTime(tz string) (string, error) {
	tzName := strings.TrimSpace(tz)
	if tzName == "" {
		tzName = "Asia/Jakarta"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.Local
		tzName = loc.String()
	}
	now := time.Now().In(loc)
	return fmt.Sprintf("Timezone: %s\nDate: %s\nWeekday: %s\nTime: %s\nISO8601: %s",
		tzName,
		now.Format("2006-01-02"),
		now.Format("Monday"),
		now.Format("15:04:05 MST"),
		now.Format(time.RFC3339),
	), nil
}

func execCalculate(expr string) (string, error) {
	cleaned := strings.TrimSpace(expr)
	if cleaned == "" {
		return "", errors.New("expression is required")
	}
	p := &mathParser{src: cleaned}
	val, err := p.parseExpr()
	if err != nil {
		return "", err
	}
	p.skipSpace()
	if p.pos < len(p.src) {
		return "", fmt.Errorf("unexpected character %q", p.src[p.pos])
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return "", errors.New("result is undefined (NaN/Inf)")
	}
	if val == math.Trunc(val) && math.Abs(val) < 1e15 {
		return strconv.FormatInt(int64(val), 10), nil
	}
	return strconv.FormatFloat(val, 'g', 12, 64), nil
}

type mathParser struct {
	src string
	pos int
}

func (p *mathParser) skipSpace() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *mathParser) parseExpr() (float64, error) {
	left, err := p.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			break
		}
		op := p.src[p.pos]
		if op != '+' && op != '-' {
			break
		}
		p.pos++
		right, err := p.parseTerm()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
	return left, nil
}

func (p *mathParser) parseTerm() (float64, error) {
	left, err := p.parsePower()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			break
		}
		op := p.src[p.pos]
		if op != '*' && op != '/' && op != '%' {
			break
		}
		p.pos++
		right, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		switch op {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, errors.New("division by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, errors.New("modulo by zero")
			}
			left = math.Mod(left, right)
		}
	}
	return left, nil
}

func (p *mathParser) parsePower() (float64, error) {
	base, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	p.skipSpace()
	if p.pos < len(p.src) && p.src[p.pos] == '^' {
		p.pos++
		exp, err := p.parsePower()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *mathParser) parseUnary() (float64, error) {
	p.skipSpace()
	if p.pos < len(p.src) {
		if p.src[p.pos] == '+' {
			p.pos++
			return p.parseUnary()
		}
		if p.src[p.pos] == '-' {
			p.pos++
			v, err := p.parseUnary()
			return -v, err
		}
	}
	return p.parsePrimary()
}

func (p *mathParser) parsePrimary() (float64, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return 0, errors.New("unexpected end of expression")
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return 0, errors.New("missing closing parenthesis")
		}
		p.pos++
		return v, nil
	}
	if unicode.IsLetter(rune(p.src[p.pos])) {
		start := p.pos
		for p.pos < len(p.src) && (unicode.IsLetter(rune(p.src[p.pos])) || unicode.IsDigit(rune(p.src[p.pos]))) {
			p.pos++
		}
		ident := strings.ToLower(p.src[start:p.pos])
		if ident == "pi" {
			return math.Pi, nil
		}
		if ident == "e" {
			return math.E, nil
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != '(' {
			return 0, fmt.Errorf("unknown identifier %q", ident)
		}
		p.pos++
		arg, err := p.parseExpr()
		if err != nil {
			return 0, err
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return 0, errors.New("missing closing parenthesis after function")
		}
		p.pos++
		switch ident {
		case "sqrt":
			return math.Sqrt(arg), nil
		case "abs":
			return math.Abs(arg), nil
		case "round":
			return math.Round(arg), nil
		case "floor":
			return math.Floor(arg), nil
		case "ceil":
			return math.Ceil(arg), nil
		case "sin":
			return math.Sin(arg), nil
		case "cos":
			return math.Cos(arg), nil
		case "tan":
			return math.Tan(arg), nil
		case "log":
			return math.Log10(arg), nil
		case "ln":
			return math.Log(arg), nil
		default:
			return 0, fmt.Errorf("unknown function %q", ident)
		}
	}
	start := p.pos
	for p.pos < len(p.src) && (unicode.IsDigit(rune(p.src[p.pos])) || p.src[p.pos] == '.') {
		p.pos++
	}
	if start == p.pos {
		return 0, fmt.Errorf("unexpected token %q", p.src[p.pos])
	}
	return strconv.ParseFloat(p.src[start:p.pos], 64)
}
