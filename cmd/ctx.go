package cmd

import (
	"context"
	"io"
	"os"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/apperrors"
)

type stdoutKey struct{}
type stderrKey struct{}
type stdinKey struct{}

// withWriters는 표준 출력/에러 대상 writer를 컨텍스트에 저장한다.
// wcli의 Command가 내보내는 writer에 접근할 수 없으므로, PersistentPreRun에서
// 주입해 Run/훅에서 outWriter/errWriter로 꺼내 쓴다.
func withWriters(ctx context.Context, out, errw io.Writer) context.Context {
	ctx = context.WithValue(ctx, stdoutKey{}, out)
	return context.WithValue(ctx, stderrKey{}, errw)
}

// withIO는 표준 입력/출력/에러 대상을 컨텍스트에 저장한다.
func withIO(ctx context.Context, in io.Reader, out, errw io.Writer) context.Context {
	ctx = withWriters(ctx, out, errw)
	return context.WithValue(ctx, stdinKey{}, in)
}

// inReader는 커맨드의 표준 입력 대상(기본 os.Stdin)을 반환한다.
func inReader(ctx *wcli.Context) io.Reader {
	if r, ok := ctx.Context.Value(stdinKey{}).(io.Reader); ok && r != nil {
		return r
	}
	return os.Stdin
}

// outWriter는 커맨드의 표준 출력 대상(기본 os.Stdout)을 반환한다.
func outWriter(ctx *wcli.Context) io.Writer {
	if w, ok := ctx.Context.Value(stdoutKey{}).(io.Writer); ok && w != nil {
		return w
	}
	return os.Stdout
}

// errWriter는 커맨드의 에러 출력 대상(기본 os.Stderr)을 반환한다.
func errWriter(ctx *wcli.Context) io.Writer {
	if w, ok := ctx.Context.Value(stderrKey{}).(io.Writer); ok && w != nil {
		return w
	}
	return os.Stderr
}

func requireExactArgs(ctx *wcli.Context, n int, msg string) error {
	if len(ctx.Args) != n {
		return apperrors.New(apperrors.KindUsage, "cmd.argcheck", msg, nil)
	}
	return nil
}

func requireMinArgs(ctx *wcli.Context, n int, msg string) error {
	if len(ctx.Args) < n {
		return apperrors.New(apperrors.KindUsage, "cmd.argcheck", msg, nil)
	}
	return nil
}

func requireMaxArgs(ctx *wcli.Context, n int, msg string) error {
	if len(ctx.Args) > n {
		return apperrors.New(apperrors.KindUsage, "cmd.argcheck", msg, nil)
	}
	return nil
}

func requireNoArgs(ctx *wcli.Context, msg string) error {
	if len(ctx.Args) != 0 {
		return apperrors.New(apperrors.KindUsage, "cmd.argcheck", msg, nil)
	}
	return nil
}
