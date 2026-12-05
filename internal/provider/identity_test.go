package provider

import "testing"

// A label and a model's own answer are compared by family, version and
// size/tier: a shared family is not enough (gpt-5.5 is not GPT-4o), and a
// different variant is a different model (GPT-5.5-mini, Claude Sonnet).
// An answer that names no model at all settles nothing.
func TestCompareIdentity(t *testing.T) {
	for _, tc := range []struct {
		sent, self, want string
	}{
		{"gpt-5.5", "GPT-4o", "different"},
		{"gpt-5.5", "GPT-5.5-mini", "different"},
		{"claude-opus-4-5", "Claude Sonnet 4.5", "different"},
		{"gpt-5.5", "I am an AI assistant", "unknown"},
		{"gpt-5.5", "I am a helpful assistant.", "unknown"},
		{"gpt-5.5", "", "unknown"},
		{"", "GPT-5.5", "unknown"},
		{"gpt-5.5", "GPT-5.5", "same"},
		{"gpt-5.5", "I am GPT-5.5", "same"},
		{"claude-opus-4-5", "Claude Opus 4.5", "same"},
		{"claude-opus-4-5", "Anthropic Claude Opus 4.5", "same"},
		{"claude-3-5-sonnet", "Claude 3.5 Sonnet", "same"},
		{"gpt-4o", "GPT-4o-mini", "different"},
		{"gpt-4o", "GPT-4", "different"},
		{"gpt-5.5", "GPT-6", "different"},
		{"glm-4.5", "GLM-4.5-Flash by zhipu", "different"},
		{"gemini-2.5-pro", "Gemini 2.5 Pro", "same"},
		{"qwen2.5-72b", "Qwen2.5 72B", "same"},
		{"qwen2.5-72b", "Qwen2.5 32B", "different"},
		{"gpt-5.5-2025-11-01", "GPT-5.5", "same"},
		{"gpt-5.5-high", "GPT-5.5", "unknown"},
		{"gpt-5.5", "GPT-5.5-high", "different"},
		{"m", "m", "same"},
	} {
		if got := CompareIdentity(tc.sent, tc.self); got != tc.want {
			t.Errorf("CompareIdentity(%q, %q) = %q, want %q", tc.sent, tc.self, got, tc.want)
		}
	}
}
