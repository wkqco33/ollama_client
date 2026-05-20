package modelprofile

import (
	"strings"

	"ollama_client/internal/config"
)

func Apply(cfg config.Config) (config.Config, string) {
	profile := resolveProfile(cfg.ModelProfile, cfg.Model)
	switch profile {
	case "small":
		return applySmall(cfg), profile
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
	case "small", "gemma", "qwen", "llama3", "deepseek":
		return requested
	}
	lower := strings.ToLower(model)
	// 크기 마커 감지 — 패밀리 감지보다 먼저 확인
	for _, marker := range []string{"0.5b", ":1b", "-1b", ":2b", "-2b", "1.5b", "mini", "tiny"} {
		if strings.Contains(lower, marker) {
			return "small"
		}
	}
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

func applySmall(cfg config.Config) config.Config {
	if cfg.PromptProfile == "default" {
		cfg.PromptProfile = "small"
	}
	if cfg.MaxSteps == 6 {
		cfg.MaxSteps = 4
	}
	if cfg.ContextCharBudget == 12000 {
		cfg.ContextCharBudget = 8000 // 5000 -> 8000 상향: num_ctx:4096 대응
	}
	if !cfg.DisableRAG {
		cfg.DisableRAG = true
	}
	if len(cfg.ModelOptions) == 0 {
		cfg.ModelOptions = map[string]any{
			"temperature": 0.1,
			"num_predict": 1024, // 512 -> 1024 상향: 상세 요약 시 잘림 방지
			"num_ctx":     4096, // 2048 -> 4096 상향: 더 넓은 사고 공간 제공
		}
	}
	if cfg.MaxToolsInPrompt == 0 {
		cfg.MaxToolsInPrompt = 8
	}
	if cfg.MemoryRecentLimit == 0 {
		cfg.MemoryRecentLimit = 20
	}
	return cfg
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
	cfg.JSONSchemaEnabled = true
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
	cfg.JSONSchemaEnabled = true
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
	cfg.JSONSchemaEnabled = true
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
