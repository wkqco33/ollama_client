package app

import (
	"context"
	"log/slog"

	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
)

type Runtime struct {
	Config            config.Config
	Logger            *slog.Logger
	TraceID           string
	WorkDir           string
	ShowTrace         bool
	Quiet             bool
	NoInput           bool
	NoColor           bool
	Yes               bool
	AgentSystemPrompt string // AGENT.md 내용 (파일이 없으면 빈 문자열)
}

type runtimeContextKey struct{}

func WithRuntime(ctx context.Context, runtime *Runtime) context.Context {
	return context.WithValue(ctx, runtimeContextKey{}, runtime)
}

func RuntimeFromContext(ctx context.Context) (*Runtime, error) {
	runtime, ok := ctx.Value(runtimeContextKey{}).(*Runtime)
	if !ok || runtime == nil {
		return nil, apperrors.New(apperrors.KindInternal, "app.RuntimeFromContext", "runtime이 초기화되지 않았습니다", nil)
	}

	return runtime, nil
}
