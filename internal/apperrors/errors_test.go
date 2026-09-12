package apperrors

import (
	"errors"
	"testing"
)

func TestErrorFormatting(t *testing.T) {
	base := errors.New("원인")
	err := New(KindIO, "cmd.test", "실패했습니다", base)

	if got := err.Error(); got != "cmd.test: 실패했습니다: 원인" {
		t.Errorf("Error() = %q", got)
	}
	if !errors.Is(err, base) {
		t.Error("Unwrap으로 원인 에러를 찾을 수 있어야 합니다")
	}

	noCause := New(KindUsage, "cmd.test", "인자가 필요합니다", nil)
	if got := noCause.Error(); got != "cmd.test: 인자가 필요합니다" {
		t.Errorf("Error() = %q", got)
	}
}

func TestErrorNilSafety(t *testing.T) {
	var nilErr *Error
	if got := nilErr.Error(); got != "" {
		t.Errorf("nil Error() = %q, want 빈 문자열", got)
	}
	if nilErr.Unwrap() != nil {
		t.Error("nil Unwrap()은 nil이어야 합니다")
	}
	if UserMessage(nil, false) != "" {
		t.Error("nil 에러의 사용자 메시지는 빈 문자열이어야 합니다")
	}
	if ExitCode(nil) != 0 {
		t.Error("nil 에러의 종료 코드는 0이어야 합니다")
	}
}

func TestUserMessage(t *testing.T) {
	wrapped := New(KindModel, "ollama.Chat", "모델 호출 실패", errors.New("connection refused"))

	if got := UserMessage(wrapped, false); got != "모델 호출 실패" {
		t.Errorf("UserMessage(debug=false) = %q", got)
	}
	if got := UserMessage(wrapped, true); got != wrapped.Error() {
		t.Errorf("UserMessage(debug=true) = %q, want %q", got, wrapped.Error())
	}

	// apperrors로 감싸지 않은 에러는 원본 메시지를 그대로 노출한다.
	raw := errors.New("unknown flag: --nope")
	if got := UserMessage(raw, false); got != "unknown flag: --nope" {
		t.Errorf("UserMessage(raw) = %q", got)
	}
}

func TestExitCodeAllKinds(t *testing.T) {
	tests := []struct {
		kind Kind
		want int
	}{
		{KindUsage, 2},
		{KindConfig, 3},
		{KindIO, 4},
		{KindModel, 5},
		{KindTool, 6},
		{KindInternal, 1},
	}

	for _, tc := range tests {
		if got := ExitCode(New(tc.kind, "op", "msg", nil)); got != tc.want {
			t.Errorf("ExitCode(%s) = %d, want %d", tc.kind, got, tc.want)
		}
	}

	if got := ExitCode(errors.New("평범한 에러")); got != 1 {
		t.Errorf("래핑되지 않은 에러의 종료 코드 = %d, want 1", got)
	}
}

func TestIsKind(t *testing.T) {
	err := New(KindTool, "op", "msg", nil)

	if !IsKind(err, KindTool) {
		t.Error("KindTool로 인식되어야 합니다")
	}
	if IsKind(err, KindUsage) {
		t.Error("KindUsage로 인식되면 안 됩니다")
	}
	if IsKind(nil, KindTool) {
		t.Error("nil은 어떤 Kind도 아닙니다")
	}

	// 감싼 에러는 가장 바깥 Kind로 분류된다(작업 분류는 바깥 래퍼가 결정).
	wrapped := New(KindIO, "outer", "바깥", err)
	if !IsKind(wrapped, KindIO) {
		t.Error("가장 바깥 KindIO로 인식되어야 합니다")
	}
	if IsKind(wrapped, KindTool) {
		t.Error("중첩된 안쪽 Kind가 바깥 분류를 덮으면 안 됩니다")
	}
	if ExitCode(wrapped) != 4 {
		t.Errorf("가장 바깥 에러의 종료 코드 = %d, want 4", ExitCode(wrapped))
	}
}
