package modelprofile

import (
	"testing"

	"ollama_client/internal/config"
)

func TestApplyGemmaProfile(t *testing.T) {
	cfg, profile := Apply(config.Config{Model: "gemma4:e4b", PromptProfile: "default", MaxSteps: 6, RequestTimeoutSeconds: 120, ToolMaxOutputBytes: 12000, ModelProfile: "auto"})
	if profile != "gemma" {
		t.Fatalf("profile = %q, want gemma", profile)
	}
	if cfg.PromptProfile != "gemma" || cfg.MaxSteps != 8 {
		t.Fatalf("unexpected config: %#v", cfg)
	}
}

func TestManualProfileKeepsDefault(t *testing.T) {
	cfg, profile := Apply(config.Config{Model: "gemma4:e4b", PromptProfile: "default", ModelProfile: "manual"})
	if profile != "default" || cfg.PromptProfile != "default" {
		t.Fatalf("unexpected result: profile=%q cfg=%#v", profile, cfg)
	}
}
