package modelprofile

import (
	"testing"

	"ollama_client/internal/config"
)

func TestResolveProfile(t *testing.T) {
	tests := []struct {
		name      string
		requested string
		model     string
		want      string
	}{
		{name: "manual은 자동 적용 안 함", requested: "manual", model: "gemma3:4b", want: "default"},
		{name: "명시 프로파일 우선", requested: "small", model: "llama3:70b", want: "small"},
		{name: "크기 마커 0.5b", requested: "auto", model: "qwen2.5:0.5b", want: "small"},
		{name: "크기 마커 mini", requested: "auto", model: "gemma-mini", want: "small"},
		{name: "크기 마커 1.5b", requested: "auto", model: "qwen:1.5b", want: "small"},
		{name: "gemma 계열", requested: "auto", model: "gemma3:4b", want: "gemma"},
		{name: "qwen 계열", requested: "auto", model: "qwen2.5:7b", want: "qwen"},
		{name: "llama3 계열", requested: "auto", model: "llama3:8b", want: "llama3"},
		{name: "llama-3 표기", requested: "auto", model: "llama-3.1:8b", want: "llama3"},
		{name: "deepseek 계열", requested: "auto", model: "deepseek-r1:7b", want: "deepseek"},
		{name: "알 수 없는 모델", requested: "auto", model: "mistral:7b", want: "default"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveProfile(tc.requested, tc.model); got != tc.want {
				t.Fatalf("resolveProfile(%q, %q) = %q, want %q", tc.requested, tc.model, got, tc.want)
			}
		})
	}
}

func TestApplySmallProfile(t *testing.T) {
	cfg := config.Default()
	cfg.Model = "qwen2.5:1.5b"
	cfg.ModelProfile = "auto"

	applied, profile := Apply(cfg)
	if profile != "small" {
		t.Fatalf("profile = %q, want small", profile)
	}
	if applied.PromptProfile != "small" || applied.MaxSteps != 4 {
		t.Errorf("small 프로파일 적용 실패: %+v", applied)
	}
	if !applied.DisableRAG {
		t.Error("small 프로파일은 RAG를 비활성화해야 합니다")
	}
	if applied.ModelOptions["temperature"] != 0.1 {
		t.Errorf("temperature = %v, want 0.1", applied.ModelOptions["temperature"])
	}
}

func TestApplyQwenAndDeepSeekProfiles(t *testing.T) {
	cfg := config.Default()
	cfg.Model = "qwen2.5:7b"

	applied, profile := Apply(cfg)
	if profile != "qwen" || applied.RequestTimeoutSeconds != 150 || !applied.JSONSchemaEnabled {
		t.Errorf("qwen 프로파일 적용 실패: profile=%q cfg=%+v", profile, applied)
	}

	cfg = config.Default()
	cfg.Model = "deepseek-r1:7b"
	applied, profile = Apply(cfg)
	if profile != "deepseek" || applied.MaxSteps != 10 || applied.RequestTimeoutSeconds != 240 {
		t.Errorf("deepseek 프로파일 적용 실패: profile=%q cfg=%+v", profile, applied)
	}
	if applied.ToolAliases["run_shell"] != "shell_run" {
		t.Errorf("deepseek 도구 별칭이 없습니다: %+v", applied.ToolAliases)
	}
}

func TestApplyLlama3Profile(t *testing.T) {
	cfg := config.Default()
	cfg.Model = "llama3:8b"

	applied, profile := Apply(cfg)
	if profile != "llama3" || applied.MaxSteps != 8 {
		t.Fatalf("llama3 프로파일 적용 실패: profile=%q cfg=%+v", profile, applied)
	}
	if applied.ToolAliases["readFile"] != "file_read" {
		t.Errorf("llama3 도구 별칭이 없습니다: %+v", applied.ToolAliases)
	}
}

func TestApplyDoesNotOverrideExplicitValues(t *testing.T) {
	cfg := config.Default()
	cfg.Model = "gemma3:4b"
	cfg.PromptProfile = "custom"
	cfg.MaxSteps = 3
	cfg.ToolMaxOutputBytes = 2048

	applied, profile := Apply(cfg)
	if profile != "gemma" {
		t.Fatalf("profile = %q, want gemma", profile)
	}
	if applied.PromptProfile != "custom" {
		t.Errorf("PromptProfile 덮어씀: %q", applied.PromptProfile)
	}
	if applied.MaxSteps != 3 {
		t.Errorf("MaxSteps 덮어씀: %d", applied.MaxSteps)
	}
	if applied.ToolMaxOutputBytes != 2048 {
		t.Errorf("ToolMaxOutputBytes 덮어씀: %d", applied.ToolMaxOutputBytes)
	}
}
