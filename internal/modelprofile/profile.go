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
	case "llama3":
		return applyLlama3(cfg), profile
	case "deepseek":
		return applyDeepSeek(cfg), profile
	default:
		return cfg, "default"
	}
}

func resolveProfile(requested, model string) string {
	switch requested {
	case "manual":
		return "default"
	case "gemma", "qwen", "llama3", "deepseek":
		return requested
	}
	lower := strings.ToLower(model)
	switch {
	case strings.Contains(lower, "gemma"):
		return "gemma"
	case strings.Contains(lower, "qwen"):
		return "qwen"
	case strings.Contains(lower, "llama-3") || strings.Contains(lower, "llama3"):
		return "llama3"
	case strings.Contains(lower, "deepseek"):
		return "deepseek"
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

func applyLlama3(cfg config.Config) config.Config {
	if cfg.PromptProfile == "default" {
		cfg.PromptProfile = "llama3"
	}
	if cfg.MaxSteps == 6 {
		cfg.MaxSteps = 8
	}
	if cfg.RequestTimeoutSeconds == 120 {
		cfg.RequestTimeoutSeconds = 180
	}
	if cfg.ToolAliases == nil {
		cfg.ToolAliases = make(map[string]string)
	}
	cfg.ToolAliases["readFile"] = "file_read"
	cfg.ToolAliases["writeFile"] = "file_write"
	return cfg
}

func applyDeepSeek(cfg config.Config) config.Config {
	if cfg.PromptProfile == "default" {
		cfg.PromptProfile = "deepseek"
	}
	if cfg.MaxSteps == 6 {
		cfg.MaxSteps = 10
	}
	if cfg.RequestTimeoutSeconds == 120 {
		cfg.RequestTimeoutSeconds = 240
	}
	if cfg.ToolAliases == nil {
		cfg.ToolAliases = make(map[string]string)
	}
	cfg.ToolAliases["read_file"] = "file_read"
	cfg.ToolAliases["write_file"] = "file_write"
	cfg.ToolAliases["run_shell"] = "shell_run"
	return cfg
}
