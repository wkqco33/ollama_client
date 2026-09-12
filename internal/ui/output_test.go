package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteThinkingGoesToStderrAndNeedsTTY(t *testing.T) {
	var out, errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false)

	// 비TTY(버퍼)에서는 색상/thinking 출력을 내보내지 않는다.
	if err := term.WriteThinkingHeader(); err != nil {
		t.Fatalf("WriteThinkingHeader() error = %v", err)
	}
	if err := term.WriteThinking("chunk"); err != nil {
		t.Fatalf("WriteThinking() error = %v", err)
	}
	if err := term.WriteThinkingEnd(); err != nil {
		t.Fatalf("WriteThinkingEnd() error = %v", err)
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("비TTY에서는 thinking 출력이 없어야 합니다: out=%q err=%q", out.String(), errOut.String())
	}
}

func TestWriteThinkingNeverWritesToStdout(t *testing.T) {
	var out, errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false).SetColor(true)

	if err := term.WriteThinking("x"); err != nil {
		t.Fatalf("WriteThinking() error = %v", err)
	}
	// 색상 설정과 무관하게 thinking은 stdout(결과 채널)으로 새면 안 된다.
	if out.Len() != 0 {
		t.Fatalf("thinking이 stdout으로 출력됐습니다: %q", out.String())
	}
}

func TestWriteLongOutputShortTextHasNoPager(t *testing.T) {
	var out, errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false)
	term.SetEnvLookup(func(string) (string, bool) { return "cat", true })

	if err := term.WriteLongOutput("짧은 출력"); err != nil {
		t.Fatalf("WriteLongOutput() error = %v", err)
	}
	if out.String() != "짧은 출력\n" {
		t.Fatalf("out = %q, want 짧은 출력\\n", out.String())
	}
}

func TestWriteLongOutputNonTTYDoesNotPage(t *testing.T) {
	var out, errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false)
	// PAGER가 잘못돼도 비TTY에서는 페이저를 호출하지 않아야 한다.
	term.SetEnvLookup(func(string) (string, bool) { return "definitely-not-a-pager", true })

	long := strings.Repeat("line\n", 40)
	if err := term.WriteLongOutput(long); err != nil {
		t.Fatalf("WriteLongOutput() error = %v", err)
	}
	if !strings.Contains(out.String(), "line") {
		t.Fatalf("긴 출력이 그대로 나가지 않았습니다: %q", out.String())
	}
}

func TestPageUsesPagerCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false)
	term.SetEnvLookup(func(key string) (string, bool) {
		if key == "PAGER" {
			return "cat", true
		}
		return "", false
	})

	if err := term.page("페이저 본문"); err != nil {
		t.Fatalf("page() error = %v", err)
	}
	if out.String() != "페이저 본문" {
		t.Fatalf("out = %q, want 페이저 본문", out.String())
	}
}

func TestPageDisabledWhenPagerEmpty(t *testing.T) {
	var out, errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false)
	term.SetEnvLookup(func(key string) (string, bool) {
		if key == "PAGER" {
			return "", true // PAGER= 는 페이저 비활성화를 뜻한다
		}
		return "", false
	})

	if err := term.page("본문"); err == nil {
		t.Fatal("PAGER= 일 때는 errNoPager가 반환되어야 합니다")
	}
	if out.Len() != 0 {
		t.Fatalf("페이저가 비활성인데 출력이 발생했습니다: %q", out.String())
	}
}
