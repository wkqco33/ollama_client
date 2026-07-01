package cmd

import (
	"strings"
	"testing"
)

func TestCommitCmdLangFlag(t *testing.T) {
	cmd := newCommitCmd()

	// 1. 기본값 검증
	langFlag := cmd.Flag("lang")
	if langFlag == nil {
		t.Fatal("lang flag is not defined")
	}
	if langFlag.DefValue != "ko" {
		t.Errorf("expected default lang flag to be 'ko', got '%s'", langFlag.DefValue)
	}

	// 2. 단축 플래그 검증
	if langFlag.Shorthand != "l" {
		t.Errorf("expected shorthand for lang flag to be 'l', got '%s'", langFlag.Shorthand)
	}

	// 3. 인자 파싱 검증
	if err := cmd.ParseFlags([]string{"--lang", "en"}); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	val, err := cmd.Flags().GetString("lang")
	if err != nil {
		t.Fatalf("failed to get lang flag value: %v", err)
	}
	if val != "en" {
		t.Errorf("expected parsed lang flag value to be 'en', got '%s'", val)
	}
}

func TestGetCommitSystemPrompt(t *testing.T) {
	tests := []struct {
		lang     string
		contains []string
	}{
		{
			lang: "ko",
			contains: []string{
				"write a concise commit message in Korean.",
				"\"사용자 인증 추가\"",
			},
		},
		{
			lang: "en",
			contains: []string{
				"write a concise commit message in English.",
				"\"Add user authentication\"",
			},
		},
		{
			lang: "fr",
			contains: []string{
				"write a concise commit message in fr.",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			prompt := getCommitSystemPrompt(tt.lang)
			for _, c := range tt.contains {
				if !strings.Contains(prompt, c) {
					t.Errorf("expected prompt to contain %q, but it did not.\nPrompt:\n%s", c, prompt)
				}
			}
		})
	}
}
