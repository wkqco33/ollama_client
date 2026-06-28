package cmd

import (
	"testing"

	"ollama_client/internal/config"
)

func TestResolvePreset_Builtin(t *testing.T) {
	cfg := config.Default()
	for _, name := range []string{"explain", "review"} {
		got, ok := resolvePreset(cfg, name)
		if !ok {
			t.Errorf("내장 프리셋 %q를 찾지 못했습니다", name)
		}
		if got == "" {
			t.Errorf("내장 프리셋 %q의 프롬프트가 비어 있습니다", name)
		}
	}
}

func TestResolvePreset_UserOverridesBuiltin(t *testing.T) {
	cfg := config.Default()
	cfg.Presets = map[string]string{"explain": "사용자 정의 explain"}

	got, ok := resolvePreset(cfg, "explain")
	if !ok {
		t.Fatal("explain 프리셋을 찾지 못했습니다")
	}
	if got != "사용자 정의 explain" {
		t.Errorf("사용자 프리셋이 내장보다 우선하지 않음: %q", got)
	}
}

func TestResolvePreset_Missing(t *testing.T) {
	cfg := config.Default()
	if _, ok := resolvePreset(cfg, "nonexistent"); ok {
		t.Error("존재하지 않는 프리셋이 발견됨")
	}
}

func TestComposeInput(t *testing.T) {
	withInstr := composeInput("Text", "본문", "요약해")
	if withInstr != "Text:\n본문\n\nInstruction: 요약해" {
		t.Errorf("instruction 포함 형식 불일치: %q", withInstr)
	}

	noInstr := composeInput("Text", "본문", "")
	if noInstr != "Text:\n본문" {
		t.Errorf("instruction 생략 형식 불일치: %q", noInstr)
	}
}
