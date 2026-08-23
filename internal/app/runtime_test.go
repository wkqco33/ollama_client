package app

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"ollama_client/internal/config"
)

func testRuntime() *Runtime {
	return &Runtime{
		Config:  config.Config{},
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		TraceID: "test-trace",
		WorkDir: "/tmp",
	}
}

func TestWithRuntimeAndRuntimeFromContext(t *testing.T) {
	rt := testRuntime()
	ctx := WithRuntime(context.Background(), rt)

	got, err := RuntimeFromContext(ctx)
	if err != nil {
		t.Fatalf("RuntimeFromContext() error = %v", err)
	}
	if got != rt {
		t.Errorf("RuntimeFromContext가 원본 runtime을 반환해야 함")
	}
	if got.TraceID != "test-trace" {
		t.Errorf("TraceID = %q, want test-trace", got.TraceID)
	}
}

func TestRuntimeFromContextWithoutRuntime(t *testing.T) {
	if _, err := RuntimeFromContext(context.Background()); err == nil {
		t.Error("runtime이 없으면 오류를 반환해야 함")
	}
}

func TestRuntimeFromContextNilValue(t *testing.T) {
	ctx := context.WithValue(context.Background(), runtimeContextKey{}, nil)
	if _, err := RuntimeFromContext(ctx); err == nil {
		t.Error("nil runtime은 오류를 반환해야 함")
	}
}
