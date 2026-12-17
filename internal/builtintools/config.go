package builtintools

import (
	"encoding/json"
	"slices"
	"strings"

	"niner/proxy/internal/db"
)

type ToolMode string

const (
	ModeAuto         ToolMode = "auto"
	ModeNative       ToolMode = "native"
	ModePromptBridge ToolMode = "prompt_bridge"
)

const settingsKey = "builtInTools"

var AllToolNames = []string{
	"web_search",
	"web_fetch",
	"get_current_time",
	"calculate",
}

type ProviderToolRule struct {
	Enabled  bool     `json:"enabled"`
	AlwaysOn bool     `json:"alwaysOn"`
	Mode     ToolMode `json:"mode"`
	Tools    []string `json:"tools"`
}

type PromptPreset struct {
	Name   string `json:"name"`
	Prefix string `json:"prefix,omitempty"`
	Suffix string `json:"suffix,omitempty"`
}

type Config struct {
	Enabled             bool                        `json:"enabled"`
	SystemPromptEnabled bool                        `json:"systemPromptEnabled"`
	SystemPrompt        string                      `json:"systemPrompt"`
	PromptGuardEnabled  bool                        `json:"promptGuardEnabled"`
	SystemPromptPrefix  string                      `json:"systemPromptPrefix,omitempty"`
	SystemPromptSuffix  string                      `json:"systemPromptSuffix,omitempty"`
	PromptPresets       []PromptPreset              `json:"promptPresets,omitempty"`
	ActivePromptPreset  string                      `json:"activePromptPreset,omitempty"`
	SearXNGURL          string                      `json:"searxngUrl"`
	MaxIterations       int                         `json:"maxIterations"`
	DefaultTools        []string                    `json:"defaultTools"`
	Providers           map[string]ProviderToolRule `json:"providers"`
}

func DefaultConfig() Config {
	return Config{
		Enabled:       true,
		SearXNGURL:    "",
		MaxIterations: 4,
		DefaultTools:  append([]string(nil), AllToolNames...),
		PromptPresets: []PromptPreset{},
		Providers:     map[string]ProviderToolRule{},
	}
}

func NormalizeConfig(cfg Config) Config {
	if cfg.MaxIterations < 1 {
		cfg.MaxIterations = 4
	} else if cfg.MaxIterations > 8 {
		cfg.MaxIterations = 8
	}
	cfg.SearXNGURL = strings.TrimSpace(cfg.SearXNGURL)
	cfg.SystemPrompt = strings.TrimSpace(cfg.SystemPrompt)
	cfg.SystemPromptPrefix = strings.TrimSpace(cfg.SystemPromptPrefix)
	cfg.SystemPromptSuffix = strings.TrimSpace(cfg.SystemPromptSuffix)
	cfg.ActivePromptPreset = strings.TrimSpace(cfg.ActivePromptPreset)
	if len(cfg.PromptPresets) > 0 {
		seen := make(map[string]int, len(cfg.PromptPresets))
		normalizedPresets := make([]PromptPreset, 0, len(cfg.PromptPresets))
		for _, p := range cfg.PromptPresets {
			name := strings.TrimSpace(p.Name)
			if name == "" {
				continue
			}
			norm := PromptPreset{
				Name:   name,
				Prefix: strings.TrimSpace(p.Prefix),
				Suffix: strings.TrimSpace(p.Suffix),
			}
			if idx, ok := seen[name]; ok {
				normalizedPresets[idx] = norm
			} else {
				seen[name] = len(normalizedPresets)
				normalizedPresets = append(normalizedPresets, norm)
			}
		}
		cfg.PromptPresets = normalizedPresets
	} else {
		cfg.PromptPresets = []PromptPreset{}
	}
	if len(cfg.DefaultTools) == 0 {
		cfg.DefaultTools = append([]string(nil), AllToolNames...)
	} else {
		cfg.DefaultTools = filterValidTools(cfg.DefaultTools)
		if len(cfg.DefaultTools) == 0 {
			cfg.DefaultTools = append([]string(nil), AllToolNames...)
		}
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]ProviderToolRule{}
	}
	normalizedProviders := make(map[string]ProviderToolRule, len(cfg.Providers))
	for k, rule := range cfg.Providers {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if rule.Mode != ModeNative && rule.Mode != ModePromptBridge {
			rule.Mode = ModeAuto
		}
		rule.Tools = filterValidTools(rule.Tools)
		normalizedProviders[key] = rule
	}
	cfg.Providers = normalizedProviders
	return cfg
}

func filterValidTools(in []string) []string {
	out := make([]string, 0, len(in))
	for _, name := range in {
		n := strings.TrimSpace(name)
		if IsBuiltInTool(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func LoadConfig(repo *db.Repo) Config {
	def := DefaultConfig()
	if repo == nil {
		return def
	}
	raw, err := repo.GetSettingsRaw()
	if err != nil || raw == nil {
		return def
	}
	val, ok := raw[settingsKey]
	if !ok || val == nil {
		return def
	}
	b, err := json.Marshal(val)
	if err != nil {
		return def
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return def
	}
	return NormalizeConfig(cfg)
}

func SaveConfig(repo *db.Repo, cfg Config) error {
	if repo == nil {
		return nil
	}
	norm := NormalizeConfig(cfg)
	return repo.UpdateSettingsRaw(map[string]any{
		settingsKey: norm,
	})
}

// ParseModelSuffix strips known built-in tool suffixes (:online, :tools, :search, :clock, :time)
// from a model name and reports whether a suffix triggered tool injection.
func ParseModelSuffix(model string) (baseModel string, suffixTools []string, triggered bool) {
	trimmed := strings.TrimSpace(model)
	lower := strings.ToLower(trimmed)

	switch {
	case strings.HasSuffix(lower, ":online"):
		return trimmed[:len(trimmed)-len(":online")], nil, true
	case strings.HasSuffix(lower, ":tools"):
		return trimmed[:len(trimmed)-len(":tools")], nil, true
	case strings.HasSuffix(lower, ":search"):
		return trimmed[:len(trimmed)-len(":search")], nil, true
	case strings.HasSuffix(lower, ":clock"):
		return trimmed[:len(trimmed)-len(":clock")], []string{"get_current_time"}, true
	case strings.HasSuffix(lower, ":time"):
		return trimmed[:len(trimmed)-len(":time")], []string{"get_current_time"}, true
	default:
		return model, nil, false
	}
}

// ResolveForRequest determines whether built-in tools should be active for a request,
// which execution mode to use, and which tool names to expose.
func ResolveForRequest(cfg Config, providerID, providerPrefix string, suffixTools []string, suffixTriggered bool) (active bool, mode ToolMode, tools []string) {
	if !cfg.Enabled {
		return false, ModeAuto, nil
	}
	var rule ProviderToolRule
	var hasRule bool
	if providerID != "" {
		rule, hasRule = cfg.Providers[providerID]
	}
	if !hasRule && providerPrefix != "" {
		rule, hasRule = cfg.Providers[providerPrefix]
	}

	if !suffixTriggered && !(hasRule && rule.Enabled && rule.AlwaysOn) {
		return false, ModeAuto, nil
	}

	if len(suffixTools) > 0 {
		tools = append([]string(nil), suffixTools...)
	} else if hasRule && len(rule.Tools) > 0 {
		tools = append([]string(nil), rule.Tools...)
	} else {
		tools = append([]string(nil), cfg.DefaultTools...)
	}

	if len(tools) == 0 {
		return false, ModeAuto, nil
	}

	mode = ModeAuto
	if hasRule && (rule.Mode == ModeNative || rule.Mode == ModePromptBridge || rule.Mode == ModeAuto) {
		mode = rule.Mode
	}
	return true, mode, tools
}
