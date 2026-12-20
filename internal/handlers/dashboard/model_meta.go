package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"strconv"
	"strings"

	"niner/proxy/internal/db"
	"niner/proxy/internal/handlerutil"
	"niner/proxy/internal/log"
	"niner/proxy/internal/providers"
)

// ModelMeta is everything the combo editor's sort dropdown needs about one
// model, in one read. The sorts are one-shot reorders of a stored list, so they
// run entirely in the browser — which means the browser needs the numbers, and
// fetching them per option would be four round trips for one dropdown.
//
// Every field is optional because every source is partial: the latency ring
// only knows models that have served a request, the registry only knows models
// it declares, and a custom model row only knows what the operator typed in.
// A zero means "not known", never "fastest" or "smallest".
type ModelMeta struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// TTFTMs and TotalMs are means over the retained requestDetails window.
	TTFTMs  int64 `json:"ttftMs"`
	TotalMs int64 `json:"totalMs"`
	// Samples is how many observations the means rest on. Zero means the model
	// has never served a request, which the sort treats as unproven rather
	// than as slow.
	Samples int64 `json:"samples"`
	// ContextWindow is the declared window, or 0 when nothing declared one.
	ContextWindow   int                   `json:"contextWindow"`
	MaxOutput       int                   `json:"maxOutput,omitempty"`
	ContextEvidence *providers.ModelLimit `json:"contextEvidence,omitempty"`
	OutputEvidence  *providers.ModelLimit `json:"outputEvidence,omitempty"`
	// Kind is the declared service kind ("llm", "embedding", "image", ...),
	// or "" when unknown. An unknown kind sorts with chat rather than last: a
	// custom model whose kind the catalog has not learned is still a chat
	// model in practice.
	Kind string `json:"kind"`
	// Vision, Reasoning and AudioInput are the capability flags the sort uses
	// to float capable models to the front.
	Vision     bool `json:"vision"`
	Reasoning  bool `json:"reasoning"`
	AudioInput bool `json:"audioInput"`
}

// HandleGetModelMeta handles GET /api/models/meta.
//
// It answers "what do I know about each of my models", which is what the combo
// editor's sort dropdown consumes. The response is a map keyed by
// "provider|model" so a caller can look a combo member up directly.
//
// Both spellings of a provider node are published — the node id the latency
// ring and the custom-model rows are keyed by, and the display prefix a combo
// member is spelled with — because that is the same duality /v1/models and the
// smart-rule candidates already carry. Publishing only one would leave the
// editor unable to match half its own members.
func (h *DashboardHandler) HandleGetModelMeta(w http.ResponseWriter, r *http.Request) {
	aggs, err := h.Repo.GetModelLatency()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	prefixMap, err := h.Repo.GetProviderNodePrefixMap()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	customs, err := h.Repo.GetCustomModels()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	out := make(map[string]ModelMeta)
	customRows := make(map[string]*db.CustomModel)

	// 1. The latency ring, keyed by the provider the gateway recorded.
	for _, a := range aggs {
		key := a.Provider + "|" + a.Model
		entry := out[key]
		entry.Provider, entry.Model = a.Provider, a.Model
		entry.TTFTMs, entry.TotalMs, entry.Samples = a.TTFTMs, a.TotalMs, a.Samples
		out[key] = entry
	}

	// 2. Custom-model rows, which carry the operator's own declarations of
	//    kind, capabilities and window. These are keyed by the storage alias,
	//    which for a node is the node id.
	for _, cm := range customs {
		if cm == nil || cm.ID == "" || cm.ProviderAlias == "" {
			continue
		}
		key := cm.ProviderAlias + "|" + cm.ID
		customRows[key] = cm
		entry := out[key]
		entry.Provider, entry.Model = cm.ProviderAlias, cm.ID
		if cm.ContextWindow > 0 {
			entry.ContextWindow = cm.ContextWindow
		}
		entry.MaxOutput = cm.MaxOutput
		if kind := strings.ToLower(strings.TrimSpace(cm.Type)); kind != "" {
			entry.Kind = kind
		}
		if cm.Caps["vision"] {
			entry.Vision = true
		}
		if cm.Caps["reasoning"] {
			entry.Reasoning = true
		}
		if cm.Caps["audio"] || cm.Caps["audioInput"] {
			entry.AudioInput = true
		}
		out[key] = entry
	}

	// 3. The static registry, which knows the kind and capabilities of every
	//    model it declares. It is consulted last so a custom row's own
	//    declaration wins over the catalog's guess.
	for key, entry := range out {
		if entry.Kind == "" {
			if kind := providers.GetProviderModelKind(entry.Provider, entry.Model); kind != "" {
				entry.Kind = kind
			}
		}
		caps := providers.GetCapabilitiesForModel(entry.Provider, entry.Model)
		if !entry.Vision && caps.Vision {
			entry.Vision = true
		}
		if !entry.Reasoning && caps.Reasoning {
			entry.Reasoning = true
		}
		if !entry.AudioInput && caps.AudioInput {
			entry.AudioInput = true
		}
		out[key] = entry
	}

	// 4. Every entry is republished under the node's display prefix, so a
	//    member spelled "cutad/model" finds the numbers recorded under the
	//    node id. The prefix spelling is what a combo stores.
	prefixed := make(map[string]ModelMeta, len(out)*2)
	for key, entry := range out {
		prefixed[key] = entry
		if prefix, ok := prefixMap[entry.Provider]; ok && prefix != "" && prefix != entry.Provider {
			prefixed[prefix+"|"+entry.Model] = entry
		}
	}

	if members := r.URL.Query()["model"]; len(members) > 0 {
		selected := make(map[string]ModelMeta, len(members))
		providersByPrefix := make(map[string]string, len(prefixMap))
		for provider, prefix := range prefixMap {
			providersByPrefix[prefix] = provider
		}
		aliases, _ := h.Repo.GetModelAliases()
		index := providers.SnapshotModelLimits()
		overrides, err := h.Repo.GetKVScopeContext(r.Context(), comboModelContextScope)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, "could not load model context overrides")
			return
		}
		for _, member := range members {
			provider, model, qualified := strings.Cut(member, "/")
			key := strings.Replace(member, "/", "|", 1)
			if !qualified {
				provider, model, qualified = strings.Cut(aliases[member], "/")
				if !qualified {
					continue
				}
			}
			canonical := providers.ResolveAlias(provider)
			if node := providersByPrefix[provider]; node != "" {
				canonical = node
			}
			entry := prefixed[provider+"|"+model]
			var custom *db.CustomModel
			for _, spelling := range []string{provider, canonical, providers.GetProviderAlias(canonical)} {
				if custom == nil {
					custom = customRows[spelling+"|"+model]
				}
				other := prefixed[spelling+"|"+model]
				if entry.Samples == 0 {
					entry.Samples, entry.TTFTMs, entry.TotalMs = other.Samples, other.TTFTMs, other.TotalMs
				}
				if entry.ContextWindow == 0 {
					entry.ContextWindow = other.ContextWindow
				}
				if entry.MaxOutput == 0 {
					entry.MaxOutput = other.MaxOutput
				}
				if entry.Kind == "" {
					entry.Kind = other.Kind
				}
				entry.Vision = entry.Vision || other.Vision
				entry.Reasoning = entry.Reasoning || other.Reasoning
				entry.AudioInput = entry.AudioInput || other.AudioInput
			}
			evidence, ambiguous := index.Resolve(canonical, model)
			if custom != nil {
				evidence = mergeDetectedModelLimits(evidence, custom.DetectedLimits, ambiguous)
				if evidence.Context.Tokens > 0 || evidence.Output.Tokens > 0 || custom.DetectedLimits != nil {
					if err := h.Repo.SaveDetectedModelLimits(r.Context(), custom, evidence); err != nil {
						log.WarnCtx(r.Context(), "models", "could not save detected limits", "model", member, "err", err)
					}
				}
			}
			manual, _ := strconv.Atoi(overrides[canonical+"|"+model])
			if manual > 0 {
				entry.ContextWindow = manual
			}
			if override := providers.LookupModelCapsOverride(canonical, model); override != nil {
				if override.ContextWindow != nil {
					entry.ContextWindow = *override.ContextWindow
				}
				if override.MaxOutput != nil {
					entry.MaxOutput = *override.MaxOutput
				}
			}
			entry.ContextWindow, entry.ContextEvidence = modelLimitMeta(entry.ContextWindow, evidence.Context)
			entry.MaxOutput, entry.OutputEvidence = modelLimitMeta(entry.MaxOutput, evidence.Output)
			sanitizeModelMetaLimits(&entry)
			caps := providers.GetCapabilitiesForModel(canonical, model)
			entry.Vision = entry.Vision || caps.Vision
			entry.Reasoning = entry.Reasoning || caps.Reasoning
			entry.AudioInput = entry.AudioInput || caps.AudioInput
			if entry.Kind == "" {
				entry.Kind = providers.GetProviderModelKind(canonical, model)
			}
			entry.Provider, entry.Model = canonical, model
			selected[key] = entry
		}
		prefixed = selected
	} else {
		var index *providers.ModelLimitIndex
		for key, entry := range prefixed {
			if entry.ContextWindow > 0 {
				entry.ContextEvidence = &providers.ModelLimit{Tokens: entry.ContextWindow, Source: "operator"}
			}
			if entry.MaxOutput > 0 {
				entry.OutputEvidence = &providers.ModelLimit{Tokens: entry.MaxOutput, Source: "operator"}
			}
			if entry.ContextWindow == 0 || entry.MaxOutput == 0 {
				if index == nil {
					snap := providers.SnapshotModelLimits()
					index = &snap
				}
				evidence, ambiguous := index.Resolve(entry.Provider, entry.Model)
				if custom := customRows[entry.Provider+"|"+entry.Model]; custom != nil {
					evidence = mergeDetectedModelLimits(evidence, custom.DetectedLimits, ambiguous)
				}
				if entry.ContextWindow == 0 && evidence.Context.Tokens > 0 {
					entry.ContextWindow = evidence.Context.Tokens
					ctx := evidence.Context
					entry.ContextEvidence = &ctx
				}
				if entry.MaxOutput == 0 && evidence.Output.Tokens > 0 {
					entry.MaxOutput = evidence.Output.Tokens
					outLimit := evidence.Output
					entry.OutputEvidence = &outLimit
				}
			}
			prefixed[key] = entry
		}
		if overrides, oerr := h.Repo.GetKVScopeContext(r.Context(), comboModelContextScope); oerr == nil {
			for k, raw := range overrides {
				manual, _ := strconv.Atoi(raw)
				if manual <= 0 {
					continue
				}
				provider, model, ok := strings.Cut(k, "|")
				if !ok {
					continue
				}
				spellings := []string{provider}
				if alias := providers.GetProviderAlias(provider); alias != "" && alias != provider {
					spellings = append(spellings, alias)
				}
				if prefix, ok := prefixMap[provider]; ok && prefix != "" && prefix != provider {
					spellings = append(spellings, prefix)
				}
				for _, sp := range spellings {
					spKey := sp + "|" + model
					entry := prefixed[spKey]
					if entry.Provider == "" {
						entry.Provider, entry.Model = provider, model
					}
					entry.ContextWindow = manual
					entry.ContextEvidence = &providers.ModelLimit{Tokens: manual, Source: "operator"}
					prefixed[spKey] = entry
				}
			}
		}
		for key, entry := range prefixed {
			if override := providers.LookupModelCapsOverride(entry.Provider, entry.Model); override != nil {
				if override.ContextWindow != nil {
					entry.ContextWindow = *override.ContextWindow
					entry.ContextEvidence = &providers.ModelLimit{Tokens: *override.ContextWindow, Source: "operator"}
				}
				if override.MaxOutput != nil {
					entry.MaxOutput = *override.MaxOutput
					entry.OutputEvidence = &providers.ModelLimit{Tokens: *override.MaxOutput, Source: "operator"}
				}
				prefixed[key] = entry
			}
		}
		for key, entry := range prefixed {
			sanitizeModelMetaLimits(&entry)
			prefixed[key] = entry
		}
	}

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"meta": prefixed})
}

func sanitizeModelMetaLimits(entry *ModelMeta) {
	if !providers.IsPlausibleMaxOutput(entry.ContextWindow, entry.MaxOutput) {
		entry.MaxOutput = 0
		entry.OutputEvidence = nil
	}
}

const comboModelContextScope = "comboModelContext"

func modelLimitMeta(manual int, detected providers.ModelLimit) (int, *providers.ModelLimit) {
	if manual > 0 {
		return manual, &providers.ModelLimit{Tokens: manual, Source: "operator"}
	}
	if detected.Tokens > 0 {
		return detected.Tokens, &detected
	}
	return 0, nil
}

func limitSourceRank(source string) int {
	switch source {
	case "operator":
		return 5
	case "provider-feed":
		return 4
	case "catalog":
		return 3
	case "registry", "peer-feed":
		return 2
	case "estimate":
		return 1
	default:
		return 0
	}
}

func mergeDetectedModelLimits(current providers.ModelLimitEvidence, stored *providers.ModelLimitEvidence, ambiguous [2]bool) providers.ModelLimitEvidence {
	if stored == nil {
		return current
	}
	merge := func(now, previous providers.ModelLimit, conflict bool) providers.ModelLimit {
		if now.Tokens == 0 && !conflict {
			return previous
		}
		if limitSourceRank(previous.Source) > limitSourceRank(now.Source) {
			return previous
		}
		return now
	}
	return providers.ModelLimitEvidence{
		Context: merge(current.Context, stored.Context, ambiguous[0]),
		Output:  merge(current.Output, stored.Output, ambiguous[1]),
	}
}

// HandleSetComboModelContext stores an explicit context limit for the combo
// editor without registering the model or changing dispatch budgets.
func (h *DashboardHandler) HandleSetComboModelContext(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model         string `json:"model"`
		ContextWindow int    `json:"contextWindow"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.UnmarshalRead(r.Body, &body); err != nil || body.ContextWindow < 1 || body.ContextWindow > providers.ModelCapsOverrideMaxTokens {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "enter a positive context window up to 10,000,000 tokens")
		return
	}
	provider, model, ok := strings.Cut(strings.TrimSpace(body.Model), "/")
	if !ok {
		aliases, _ := h.Repo.GetModelAliases()
		provider, model, ok = strings.Cut(aliases[body.Model], "/")
	}
	if !ok || provider == "" || model == "" || strings.Contains(provider, "|") {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "a provider/model ID is required")
		return
	}
	canonical := providers.ResolveAlias(provider)
	if node, _, err := h.Repo.GetProviderNodeByPrefix(provider); err == nil && node != nil {
		canonical = node.ID
	}
	if err := h.Repo.SetKVContext(r.Context(), comboModelContextScope, canonical+"|"+model, strconv.Itoa(body.ContextWindow)); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "could not save context window")
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"contextWindow": body.ContextWindow})
}
