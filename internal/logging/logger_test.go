package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewInfoLevelByDefault(t *testing.T) {
	var buf bytes.Buffer
	logger := New(false, &buf)
	logger.Debug("debug-msg")
	logger.Info("info-msg")
	if strings.Contains(buf.String(), "debug-msg") {
		t.Error("debug 레벨 메시지가 기본(Info) 로거에 출력되면 안 됨")
	}
	if !strings.Contains(buf.String(), "info-msg") {
		t.Error("info 레벨 메시지가 출력되어야 함")
	}
}

func TestNewDebugAddsDebugAndSource(t *testing.T) {
	var buf bytes.Buffer
	logger := New(true, &buf)
	logger.Debug("debug-msg")
	out := buf.String()
	if !strings.Contains(out, "debug-msg") {
		t.Error("debug=true이면 debug 메시지가 출력되어야 함")
	}
	if !strings.Contains(out, "logger_test.go") {
		t.Errorf("AddSource가 켜지면 소스 위치가 포함되어야 함: %q", out)
	}
}

func TestNewTraceIDLength(t *testing.T) {
	id, err := NewTraceID()
	if err != nil {
		t.Fatalf("NewTraceID() error = %v", err)
	}
	if len(id) != 16 { // 8바이트 → 16 hex
		t.Errorf("TraceID 길이 = %d, want 16", len(id))
	}
}

func TestNewTraceIDUnique(t *testing.T) {
	a, _ := NewTraceID()
	b, _ := NewTraceID()
	if a == b {
		t.Error("연속 호출 TraceID가 같으면 안 됨")
	}
}
