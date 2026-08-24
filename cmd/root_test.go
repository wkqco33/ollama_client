package cmd

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/config"
)

func TestShowThinkingIsPersistentFlag(t *testing.T) {
	opts := &rootOptions{}
	cmd := newRootCmd(opts)

	// --show-thinking가 persistent 플래그로 등록되어 있어야 한다.
	var found bool
	for _, f := range cmd.PersistentFlags().All() {
		if f.Name == "show-thinking" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("--show-thinking is not registered as a persistent flag")
	}

	// 하위 커맨드 앞에 와도 파싱되어 opts에 바인딩되어야 한다.
	if _, err := cmd.PersistentFlags().Parse([]string{"--show-thinking"}); err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if !opts.ShowTrace {
		t.Fatal("opts.ShowTrace should be true when --show-thinking is parsed")
	}
}

func TestApplyFlagOverrides_OnlyChangedFlags(t *testing.T) {
	cfg := config.Default()
	opts := &rootOptions{Debug: true, Host: "http://x", Model: "m", Think: true, NoThink: false}
	cmd := newRootCmd(opts)

	// 아무 플래그도 변경되지 않으면 설정을 건드리지 않는다.
	got := applyFlagOverrides(cfg, cmd, opts)
	if got.Debug || got.Host != cfg.Host || got.Model != cfg.Model || got.Think != nil {
		t.Errorf("변경되지 않은 플래그가 적용됨: %+v", got)
	}

	// --debug, --host, --model, --think 변경 시 반영
	if _, err := cmd.PersistentFlags().Parse([]string{"--debug", "--host", "http://y", "--model", "m2", "--think"}); err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got = applyFlagOverrides(cfg, cmd, opts)
	if !got.Debug || got.Host != "http://y" || got.Model != "m2" {
		t.Errorf("플래그 오버라이드 실패: %+v", got)
	}
	if got.Think == nil || !*got.Think {
		t.Error("--think는 Think=true로 설정되어야 함")
	}
}

func TestApplyFlagOverrides_NoThink(t *testing.T) {
	cfg := config.Default()
	opts := &rootOptions{NoThink: true}
	cmd := newRootCmd(opts)
	if _, err := cmd.PersistentFlags().Parse([]string{"--no-think"}); err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got := applyFlagOverrides(cfg, cmd, opts)
	if got.Think == nil || *got.Think {
		t.Error("--no-think는 Think=false로 설정되어야 함")
	}
}

func TestWithWritersAndAccessors(t *testing.T) {
	var out, errOut bytes.Buffer
	ctx := &wcli.Context{Context: withWriters(context.Background(), &out, &errOut)}
	if outWriter(ctx) != &out {
		t.Error("outWriter()가 주입된 writer를 반환해야 함")
	}
	if errWriter(ctx) != &errOut {
		t.Error("errWriter()가 주입된 writer를 반환해야 함")
	}
}

func TestWritersDefaultToStdoutStderr(t *testing.T) {
	ctx := &wcli.Context{Context: context.Background()}
	if outWriter(ctx) != io.Discard && outWriter(ctx) == nil {
		t.Error("outWriter() 기본값이 있어야 함")
	}
	if errWriter(ctx) == nil {
		t.Error("errWriter() 기본값이 있어야 함")
	}
}
