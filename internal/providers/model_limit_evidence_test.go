package providers

import "testing"

func TestModelLimitEvidence(t *testing.T) {
	t.Cleanup(ClearLiveProviderTokenLimits)
	RegisterLiveProviderTokenLimits("peer-evidence-test", map[string][2]int{
		"deepseek/deepseek-v4.1-flash": {1_000_000, 384_000},
		"z-ai/evidence-70b:free":       {128_000, 8192},
		"z-ai/evidence-conflict":       {128_000, 8192},
	})
	RegisterLiveProviderTokenLimits("other-evidence-test", map[string][2]int{
		"zai-org/evidence-conflict": {64_000, 8192},
		"free-ai":                   {128_000, 8192},
	})
	RegisterLiveProviderTokenLimits("s2api", map[string][2]int{
		"zai-org/evidence-70b-free": {256_000, 0},
	})
	index := SnapshotModelLimits()
	for _, tc := range []struct {
		provider, model string
		context         int
		source          string
	}{
		{"munito", "deepseek-ai/deepseek-v4.1-flash-1017", 1_000_000, ""},
		{"munito", "zai-org/evidence-70b-free", 0, ""},
		{"s2api", "zai-org/evidence-70b-free", 256_000, "provider-feed"},
		{"munito", "zai-org/evidence-7b-free", 0, ""},
		{"munito", "zai-org/evidence-conflict", 0, ""},
		{"munito", "free-ai", 0, ""},
	} {
		got, _ := index.Resolve(tc.provider, tc.model)
		if got.Context.Tokens != tc.context || tc.source != "" && got.Context.Source != tc.source {
			t.Errorf("%s/%s: context=%+v, want %d (%s)", tc.provider, tc.model, got.Context, tc.context, tc.source)
		}
	}
	got, ambiguous := index.Resolve("munito", "zai-org/evidence-conflict")
	if !ambiguous[0] || ambiguous[1] || got.Output.Tokens != 8192 {
		t.Fatalf("context ambiguity should not discard the agreeing output limit: %+v %v", got, ambiguous)
	}
}

func TestPlausibleMaxOutputAndEvidenceFilter(t *testing.T) {
	cases := []struct {
		ctx, out int
		want     int
	}{
		{1_048_576, 943_718, 0},
		{262_144, 235_929, 0},
		{1_048_576, 65_536, 65_536},
		{128_000, 64_000, 64_000},
		{128_000, 64_001, 0},
		{0, 65_536, 65_536},
	}
	for _, tc := range cases {
		if got := TrustedMaxOutput(tc.ctx, tc.out); got != tc.want {
			t.Errorf("TrustedMaxOutput(%d, %d) = %d, want %d", tc.ctx, tc.out, got, tc.want)
		}
	}

	t.Cleanup(ClearLiveProviderTokenLimits)
	RegisterLiveProviderTokenLimits("fabric-feed", map[string][2]int{
		"vendor/synth-out": {1_048_576, 943_718},
		"vendor/real-out":  {1_048_576, 65_536},
	})
	index := SnapshotModelLimits()
	synth, _ := index.Resolve("fabric-feed", "vendor/synth-out")
	if synth.Context.Tokens != 1_048_576 || synth.Output.Tokens != 0 {
		t.Fatalf("synthetic output should be unknown while keeping context: %+v", synth)
	}
	real, _ := index.Resolve("fabric-feed", "vendor/real-out")
	if real.Context.Tokens != 1_048_576 || real.Output.Tokens != 65_536 {
		t.Fatalf("real output should survive: %+v", real)
	}
}

func TestCrossProviderCatalogAndFamilyEstimate(t *testing.T) {
	catalogMu.Lock()
	prev := globalCatalog
	globalCatalog = &SyncedCatalog{
		Providers: map[string]map[string]SyncedModelLimits{
			"deepseek": {
				"custom-ds-match": {ContextWindow: 1_000_000, MaxOutput: 65_536},
			},
			"alpha": {
				"shared-ambig": {ContextWindow: 128_000, MaxOutput: 8192},
			},
			"beta": {
				"shared-ambig": {ContextWindow: 256_000, MaxOutput: 8192},
			},
		},
	}
	catalogMu.Unlock()
	t.Cleanup(func() {
		catalogMu.Lock()
		globalCatalog = prev
		catalogMu.Unlock()
	})

	index := SnapshotModelLimits()

	// Cross-provider catalog lookup matches custom provider with conservative normalization.
	got, _ := index.Resolve("munito", "deepseek-ai/custom-ds-match-20261017:free")
	if got.Context.Tokens != 1_000_000 || got.Context.Source != "catalog" || got.Output.Tokens != 65_536 {
		t.Fatalf("cross-provider catalog match failed: %+v", got)
	}

	// Conflicting cross-provider entries remain unknown for the conflicting field.
	ambig, flags := index.Resolve("s2api", "shared-ambig")
	if !flags[0] || ambig.Context.Tokens != 0 || ambig.Output.Tokens != 8192 {
		t.Fatalf("ambiguous catalog match should reject context while keeping output: %+v %v", ambig, flags)
	}

	// Generic gateway alias stays Unknown (no catalog/pattern guess).
	freeAI, _ := index.Resolve("crown", "free-ai")
	if freeAI.Context.Tokens != 0 || freeAI.Output.Tokens != 0 {
		t.Fatalf("free-ai must stay Unknown, got %+v", freeAI)
	}

	// Unknown model that matches a family pattern returns source="estimate" ("perkiraan").
	est, _ := index.Resolve("munito", "my-custom-gemini-2.5-endpoint")
	if est.Context.Tokens != 1_048_576 || est.Context.Source != "estimate" {
		t.Fatalf("family estimate expected for gemini-2.5 variant, got %+v", est)
	}

	// Completely unknown model stays 0 (no fabricated 128K/200K default).
	unk, _ := index.Resolve("s2api", "completely-unknown-xyz-99")
	if unk.Context.Tokens != 0 || unk.Output.Tokens != 0 {
		t.Fatalf("unknown model must stay 0 without default floor, got %+v", unk)
	}
}
