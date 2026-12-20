package providers

import (
	"regexp"
	"strings"
	"time"
)

// ModelLimit identifies the evidence for one token limit.
type ModelLimit struct {
	Tokens   int    `json:"tokens"`
	Source   string `json:"source"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

type ModelLimitEvidence struct {
	Context ModelLimit `json:"context"`
	Output  ModelLimit `json:"output"`
}

type limitDeclaration struct {
	provider, model, vendor, slug, source string
	values                                [2]int
}

// ModelLimitIndex is a read-only snapshot of exact token declarations. It
// never consults the routing fallback or fetches upstream.
type ModelLimitIndex struct {
	bySlug map[string][]limitDeclaration
}

func SnapshotModelLimits() ModelLimitIndex {
	index := ModelLimitIndex{bySlug: make(map[string][]limitDeclaration)}
	add := func(provider, model, source string, context, output int) {
		if context <= 0 && output <= 0 {
			return
		}
		vendor, slug := modelLimitIdentity(provider, model)
		base := withoutFreeTier(slug)
		index.bySlug[base] = append(index.bySlug[base], limitDeclaration{
			provider: ResolveAlias(provider), model: model, vendor: vendor, slug: slug,
			source: source, values: [2]int{context, output},
		})
	}
	liveProviderTokenLimitsMu.RLock()
	for provider, models := range liveProviderTokenLimits {
		for model, limits := range models {
			add(provider, model, "peer-feed", limits[0], limits[1])
		}
	}
	liveProviderTokenLimitsMu.RUnlock()
	for model, caps := range modelCapabilities {
		add("", model, "registry", caps.ContextWindow, caps.MaxOutput)
	}
	for provider, models := range providerCapabilities {
		for model, caps := range models {
			add(provider, model, "registry", caps.ContextWindow, caps.MaxOutput)
		}
	}
	providerTokenLimitsMu.RLock()
	for provider, models := range providerTokenLimits {
		for model, limits := range models {
			add(provider, model, "registry", limits[0], limits[1])
		}
	}
	providerTokenLimitsMu.RUnlock()
	catalogMu.RLock()
	if globalCatalog != nil {
		for provider, models := range globalCatalog.Providers {
			for model, limits := range models {
				add(provider, model, "catalog", limits.ContextWindow, limits.MaxOutput)
			}
		}
	}
	catalogMu.RUnlock()
	return index
}

// Resolve matches identities before comparing numbers. Conflicting evidence
// at the best available rank leaves that field unknown.
//
// Resolution order (context and output independently):
//  1. provider-feed (rank 5) — provider's own live catalog feed
//  2. catalog same-provider (rank 4) — synced models.dev entry for provider+model
//  3. registry same-provider (rank 3) — exact static table entry for provider+model
//  4. cross-provider exact slug (rank 2) — peer-feed / models.dev / registry
//  5. cross-provider base slug (rank 1) — after conservative :free/-free strip
//  6. family pattern estimate (source="estimate") — labeled "perkiraan" in UI
//  7. unknown (0) — never a fabricated default (128K/200K)
func (index ModelLimitIndex) Resolve(provider, model string) (ModelLimitEvidence, [2]bool) {
	vendor, slug := modelLimitIdentity(provider, model)
	baseSlug := withoutFreeTier(slug)
	canonical := ResolveAlias(provider)
	var results [2]ModelLimit
	var ambiguous [2]bool
	var ranks [2]int
	var vendors [2]string
	genericAlias := isGenericGatewayModel(baseSlug)
	for _, d := range index.bySlug[baseSlug] {
		if vendor != "" && d.vendor != "" && vendor != d.vendor {
			continue
		}
		rank, source := 1, d.source
		if d.slug == slug {
			rank = 2
		}
		sameProvider := d.provider != "" && (d.provider == canonical || isCatalogProvider(canonical, d.provider, d.source))
		if sameProvider && strings.EqualFold(strings.TrimPrefix(model, "models/"), strings.TrimPrefix(d.model, "models/")) {
			switch source {
			case "peer-feed":
				rank, source = 5, "provider-feed"
			case "catalog":
				rank = 4
			default:
				rank = 3
			}
		}
		// Gateway aliases do not identify the underlying model across providers.
		if genericAlias && rank < 5 {
			continue
		}
		for i, tokens := range d.values {
			if tokens <= 0 || rank < ranks[i] {
				continue
			}
			// Do not let fabricated max output (>50% of its declared context)
			// win or create conflicts; raw declarations stay untouched.
			if i == 1 && !IsPlausibleMaxOutput(d.values[0], tokens) {
				continue
			}
			value := ModelLimit{Tokens: tokens, Source: source, Provider: d.provider, Model: d.model}
			if rank > ranks[i] {
				ranks[i], results[i], vendors[i], ambiguous[i] = rank, value, d.vendor, false
				continue
			}
			if results[i].Tokens != tokens || (vendor == "" && vendors[i] != "" && d.vendor != "" && vendors[i] != d.vendor) {
				ambiguous[i] = true
			}
			if vendors[i] == "" {
				vendors[i] = d.vendor
			}
			// Stable provenance when multiple declarations agree.
			old := results[i]
			if value.Source+"|"+value.Provider+"|"+value.Model < old.Source+"|"+old.Provider+"|"+old.Model {
				results[i] = value
			}
		}
	}
	for i := range results {
		if ambiguous[i] {
			results[i] = ModelLimit{}
		}
	}
	// Family pattern fallback ("perkiraan"): fill only fields that have neither
	// authoritative evidence nor a conflict, and never guess for generic aliases.
	if !genericAlias && ((results[0].Tokens == 0 && !ambiguous[0]) || (results[1].Tokens == 0 && !ambiguous[1])) {
		estCtx, estOut, pattern := LookupPatternTokenLimits(model)
		if results[0].Tokens == 0 && !ambiguous[0] && estCtx > 0 {
			results[0] = ModelLimit{Tokens: estCtx, Source: "estimate", Model: pattern}
		}
		if results[1].Tokens == 0 && !ambiguous[1] && estOut > 0 && IsPlausibleMaxOutput(results[0].Tokens, estOut) {
			results[1] = ModelLimit{Tokens: estOut, Source: "estimate", Model: pattern}
		}
	}
	if !IsPlausibleMaxOutput(results[0].Tokens, results[1].Tokens) {
		results[1] = ModelLimit{}
	}
	return ModelLimitEvidence{Context: results[0], Output: results[1]}, ambiguous
}

func isGenericGatewayModel(baseSlug string) bool {
	switch baseSlug {
	case "free-ai", "auto", "default", "free", "latest":
		return true
	}
	return false
}

func isCatalogProvider(provider, candidate, source string) bool {
	if source != "catalog" || provider == "" {
		return false
	}
	for _, key := range catalogProviderKeys(provider) {
		if key == candidate {
			return true
		}
	}
	return false
}

var modelDateSuffix = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{8}|\d{4})$`)

func modelLimitIdentity(provider, model string) (vendor, slug string) {
	model = strings.ToLower(strings.TrimSpace(model))
	model = strings.TrimPrefix(model, "models/")
	model = strings.TrimPrefix(model, "hf:")
	prefix, leaf, qualified := strings.CutLast(model, "/")
	if qualified {
		vendor, slug = prefix, leaf
		if _, last, multi := strings.CutLast(vendor, "/"); multi {
			vendor = last
		}
		switch vendor {
		case "deepseek-ai":
			vendor = "deepseek"
		case "zai-org":
			vendor = "z-ai"
		}
		if ResolveAlias(vendor) == ResolveAlias(provider) {
			vendor = ""
		}
	} else {
		slug = model
	}
	base := withoutFreeTier(slug)
	date := modelDateSuffix.FindStringSubmatchIndex(base)
	if date != nil {
		raw := base[date[2]:date[3]]
		format := "2006-01-02"
		switch len(raw) {
		case 4:
			raw, format = "2000"+raw, "20060102"
		case 8:
			format = "20060102"
		}
		if parsed, err := time.Parse(format, raw); err == nil && parsed.Year() >= 2000 {
			slug = base[:date[0]] + slug[len(base):]
		}
	}
	// Colon and dash are alternate spellings of the explicit free tier.
	slug = strings.TrimSuffix(slug, ":free")
	if strings.HasSuffix(model, ":free") {
		slug += "-free"
	}
	return
}

func withoutFreeTier(slug string) string {
	return strings.TrimSuffix(strings.TrimSuffix(slug, ":free"), "-free")
}

// IsPlausibleMaxOutput reports whether maxOutput is trustworthy relative to
// contextWindow. Some feeds fabricate max_output as ~90% of context (e.g.
// 943718 for 1048576, 235929 for 262144). Any value strictly above 50% of a
// known context window is treated as unknown for display, grouping, and
// clamping while raw feed/stored values remain untouched.
func IsPlausibleMaxOutput(contextWindow, maxOutput int) bool {
	if maxOutput <= 0 {
		return false
	}
	if contextWindow > 0 && int64(maxOutput)*2 > int64(contextWindow) {
		return false
	}
	return true
}

// TrustedMaxOutput returns maxOutput when it passes IsPlausibleMaxOutput, or 0.
func TrustedMaxOutput(contextWindow, maxOutput int) int {
	if !IsPlausibleMaxOutput(contextWindow, maxOutput) {
		return 0
	}
	return maxOutput
}
