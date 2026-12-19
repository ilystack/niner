package providers

import "testing"

func TestClampDeepseekEffort(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		model    string
		level    string
		want     string
	}{
		{
			// zen's free deepseek-v4.1-flash publishes low|high|max and its
			// upstream takes the level verbatim.
			name:     "zen free deepseek keeps low",
			provider: "opencode",
			model:    "deepseek-v4.1-flash-free",
			level:    "low",
			want:     "low",
		},
		{
			name:     "zen free deepseek maps xhigh onto its declared max",
			provider: "opencode",
			model:    "deepseek-v4.1-flash-free",
			level:    "xhigh",
			want:     "max",
		},
		{
			name:     "zen free deepseek has no medium, so it clamps to high",
			provider: "opencode",
			model:    "deepseek-v4.1-flash-free",
			level:    "medium",
			want:     "high",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClampDeepseekEffort(tt.provider, tt.model, tt.level); got != tt.want {
				t.Errorf("ClampDeepseekEffort(%q, %q, %q) = %q, want %q",
					tt.provider, tt.model, tt.level, got, tt.want)
			}
		})
	}
}

// A level set that declares no "max" at all must still be downgraded rather than
// passing "max" through: an absent level set means the model never advertised max.
func TestClampDeepseekEffort_UndeclaredMaxIsDowngraded(t *testing.T) {
	if got := ClampDeepseekEffort("no-such-provider", "no-such-model", "max"); got != "high" {
		t.Errorf("undeclared model: got %q, want high", got)
	}
}
