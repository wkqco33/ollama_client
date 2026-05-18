package modelprofile

import (
	"strings"

	"ollama_client/internal/config"
)

func Apply(cfg config.Config) (config.Config, string) {
	profile := resolveProfile(cfg.ModelProfile, cfg.Model)
	switch profile {
	case "gemma":
		return applyGemma(cfg), profile
	case "qwen":
		return applyQwen(cfg), profile
	default:
		return cfg, "default"
	}
}

func resolveProfile(requested, model string) string {
	switch requested {
	case "manual":
		return "default"
	case "gemma", "qwen":
		return requested
	}
	lower := strings.ToLower(model)
	switch {
	case strings.Contains(lower, "gemma"):
		return "gemma"
	case strings.Contains(lower, "qwen"):
		return "qwen"
	default:
		return "default"
	}
}

func applyGemma(cfg config.Config) config.Config {
	if cfg.PromptProfile == "default" {
		cfg.PromptProfile = "gemma"
	}
	if cfg.MaxSteps == 6 {
		cfg.MaxSteps = 8
	}
	if cfg.RequestTimeoutSeconds == 120 {
		cfg.RequestTimeoutSeconds = 180
	}
	if cfg.ToolMaxOutputBytes == 12000 {
		cfg.ToolMaxOutputBytes = 10000
	}
	return cfg
}

func applyQwen(cfg config.Config) config.Config {
	if cfg.PromptProfile == "default" {
		cfg.PromptProfile = "qwen"
	}
	if cfg.MaxSteps == 6 {
		cfg.MaxSteps = 6
	}
	if cfg.RequestTimeoutSeconds == 120 {
		cfg.RequestTimeoutSeconds = 150
	}
	return cfg
}
