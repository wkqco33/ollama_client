package cmd

import (
	"strings"
	"testing"

	"ollama_client/internal/apperrors"
)

func TestHelpTemplateIncludesPathExamplesAndLinks(t *testing.T) {
	tmpl := helpTemplate("ollac config set profile", "<name>", false)

	for _, want := range []string{
		"ollac config set profile",
		"<name>",
		"예시:",
		"ollac config set profile small",
		docsURL,
		issuesURL,
	} {
		if !strings.Contains(tmpl, want) {
			t.Errorf("도움말 템플릿에 %q가 없습니다\n%s", want, tmpl)
		}
	}
}

func TestHelpTemplateMarksSubCommands(t *testing.T) {
	tmpl := helpTemplate("ollac config", "", true)
	if !strings.Contains(tmpl, "ollac config [command] [flags]") {
		t.Fatalf("하위 커맨드 표기가 없습니다: %s", tmpl)
	}
}

func TestCommandArgs(t *testing.T) {
	tests := []struct {
		use  string
		want string
	}{
		{"chat [prompt]", "[prompt]"},
		{"list", ""},
		{"query <question>", "<question>"},
	}
	for _, tc := range tests {
		if got := commandArgs(tc.use); got != tc.want {
			t.Errorf("commandArgs(%q) = %q, want %q", tc.use, got, tc.want)
		}
	}
}

func TestRegistryValidate(t *testing.T) {
	opts := &rootOptions{}
	_, registry := newRootCommand(opts)

	tests := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{name: "유효한 최상위 커맨드", args: []string{"chat", "hi"}},
		{name: "유효한 중첩 커맨드", args: []string{"config", "set", "profile", "small"}},
		{name: "리프 커맨드의 인자는 검증하지 않음", args: []string{"run", "아무", "문장"}},
		{name: "커맨드 뒤 전역 플래그", args: []string{"chat", "--model", "m"}},
		{name: "알 수 없는 최상위 커맨드", args: []string{"bogus"}, wantErr: true},
		{name: "알 수 없는 중첩 커맨드", args: []string{"config", "bogus"}, wantErr: true},
		{name: "빈 인자", args: nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := registry.validate(tc.args)
			if tc.wantErr && err == nil {
				t.Fatalf("validate(%v)는 오류를 반환해야 합니다", tc.args)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("validate(%v) 오류: %v", tc.args, err)
			}
			if tc.wantErr && !apperrors.IsKind(err, apperrors.KindUsage) {
				t.Fatalf("오류 종류 = %v, want usage", err)
			}
		})
	}
}

func TestRegistryValidateAfterNormalize(t *testing.T) {
	opts := &rootOptions{}
	cmd, registry := newRootCommand(opts)

	// 실제 실행 경로와 동일하게 전역 플래그를 뒤로 옮긴 뒤 검증해야 한다.
	args := normalizeArgs([]string{"--model", "llama3.2", "chat", "hi"}, globalFlagSpecs(cmd))
	if err := registry.validate(args); err != nil {
		t.Fatalf("validate(%v) 오류: %v", args, err)
	}

	args = normalizeArgs([]string{"--yes", "bogus"}, globalFlagSpecs(cmd))
	if err := registry.validate(args); err == nil {
		t.Fatalf("알 수 없는 커맨드가 통과됨: %v", args)
	}
}

func TestUnknownCommandErrorSuggestsNearest(t *testing.T) {
	children := map[string]bool{"chat": true, "clean": true}
	err := unknownCommandError("ollac", "chatt", children)

	msg := err.Error()
	if !strings.Contains(msg, "ollac chat") {
		t.Errorf("유사 명령 제안이 없습니다: %s", msg)
	}
	if apperrors.ExitCode(err) != 2 {
		t.Errorf("종료 코드 = %d, want 2", apperrors.ExitCode(err))
	}
}

func TestNearestCommand(t *testing.T) {
	names := []string{"chat", "clean", "config"}
	if got := nearestCommand("chatt", names); got != "chat" {
		t.Errorf("nearestCommand = %q, want chat", got)
	}
	if got := nearestCommand("zzzzzz", names); got != "" {
		t.Errorf("nearestCommand = %q, want 빈 문자열", got)
	}
}

func TestLevenshtein(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "abc", 0},
		{"abc", "abd", 1},
		{"chat", "chatt", 1},
		{"kitten", "sitting", 3},
	}
	for _, tc := range tests {
		if got := levenshtein(tc.a, tc.b); got != tc.want {
			t.Errorf("levenshtein(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestHelpExamplesKeysResolve(t *testing.T) {
	opts := &rootOptions{}
	_, registry := newRootCommand(opts)

	known := make(map[string]bool, len(registry.paths))
	for _, path := range registry.paths {
		known[path] = true
	}

	for path := range helpExamples {
		if !known[path] {
			t.Errorf("helpExamples의 키 %q가 실제 커맨드 경로가 아닙니다", path)
		}
	}
}
