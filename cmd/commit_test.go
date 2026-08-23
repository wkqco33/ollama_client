package cmd

import (
	"strings"
	"testing"

	"github.com/wkqco33/wcli"
)

func TestCommitCmdLangFlag(t *testing.T) {
	cmd := newCommitCmd()

	var langFlag *wcli.Flag
	for _, f := range cmd.Flags().All() {
		if f.Name == "lang" {
			langFlag = f
			break
		}
	}
	if langFlag == nil {
		t.Fatal("lang flag is not defined")
	}

	// 1. 기본값 검증
	if langFlag.DefaultVal != "ko" {
		t.Errorf("expected default lang flag to be 'ko', got '%s'", langFlag.DefaultVal)
	}

	// 2. 단축 플래그 검증
	if langFlag.Shorthand != "l" {
		t.Errorf("expected shorthand for lang flag to be 'l', got '%s'", langFlag.Shorthand)
	}

	// 3. 인자 파싱 검증
	if _, err := cmd.Flags().Parse([]string{"--lang", "en"}); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}
	if !cmd.Flags().Changed("lang") {
		t.Errorf("lang flag should be changed after parsing --lang en")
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
