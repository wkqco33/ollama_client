package ui

import (
	"bytes"
	"strings"
	"testing"

	"ollama_client/internal/apperrors"
)

func TestConfirmRejectsNonTTYInput(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false).
		SetInput(strings.NewReader("y\n"))

	ok, err := term.Confirm("계속?")
	if ok {
		t.Fatal("비TTY에서는 확인이 승인되면 안 됩니다")
	}
	if !apperrors.IsKind(err, apperrors.KindUsage) {
		t.Fatalf("오류 종류 = %v, want usage (err=%v)", err, err)
	}
	if apperrors.ExitCode(err) != 2 {
		t.Fatalf("종료 코드 = %d, want 2", apperrors.ExitCode(err))
	}
	if !strings.Contains(err.Error(), "--yes") {
		t.Errorf("비대화형 대안(--yes) 안내가 없습니다: %v", err)
	}
}

func TestConfirmAutoConfirmSkipsPrompt(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false).
		SetInput(strings.NewReader("")).
		SetAutoConfirm(true)

	ok, err := term.Confirm("계속?")
	if err != nil {
		t.Fatalf("--yes에서는 오류가 없어야 합니다: %v", err)
	}
	if !ok {
		t.Fatal("--yes에서는 승인되어야 합니다")
	}
}

func TestConfirmRespectsNoInput(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false).
		SetNoInput(true).
		SetAutoConfirm(true)

	// --yes가 우선하면 프롬프트 없이 승인된다.
	if ok, err := term.Confirm("계속?"); err != nil || !ok {
		t.Fatalf("--yes 우선 처리 실패: ok=%v err=%v", ok, err)
	}

	// --no-input만 있으면 사용법 오류로 실패한다.
	term = NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false).SetNoInput(true)
	_, err := term.Confirm("계속?")
	if !apperrors.IsKind(err, apperrors.KindUsage) {
		t.Fatalf("오류 종류 = %v, want usage", err)
	}
	if !strings.Contains(err.Error(), "--no-input") {
		t.Errorf("--no-input 사유가 안내되지 않습니다: %v", err)
	}
}

func TestConfirmToolExecutionRejectsNonTTY(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false).
		SetInput(strings.NewReader(""))

	_, err := term.ConfirmToolExecution("file_read", map[string]any{"path": "a.go"})
	if !apperrors.IsKind(err, apperrors.KindUsage) {
		t.Fatalf("오류 종류 = %v, want usage", err)
	}
}

func TestSelectFromListRejectsNonTTY(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false).
		SetInput(strings.NewReader("0\n"))

	_, err := term.SelectFromList("선택", []string{"a", "b"})
	if !apperrors.IsKind(err, apperrors.KindUsage) {
		t.Fatalf("오류 종류 = %v, want usage", err)
	}
}

func TestCanPromptFalseForBuffers(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false)
	if term.CanPrompt() {
		t.Fatal("bytes.Buffer 입력은 대화형으로 취급되면 안 됩니다")
	}
}

func TestIsTTYHelpersRejectNonFiles(t *testing.T) {
	if isTTYReader(strings.NewReader("x")) {
		t.Error("문자열 리더는 TTY가 아닙니다")
	}
	if isTTYWriter(&bytes.Buffer{}) {
		t.Error("bytes.Buffer는 TTY가 아닙니다")
	}
}
