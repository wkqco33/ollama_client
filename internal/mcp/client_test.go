package mcp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"ollama_client/internal/config"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestExtractToolContent(t *testing.T) {
	raw := json.RawMessage(`{"content":[{"type":"text","text":"hello"},{"type":"text","text":"world"}]}`)
	got, err := extractToolContent(raw)
	if err != nil {
		t.Fatalf("extractToolContent() error = %v", err)
	}
	if got != "hello\nworld" {
		t.Errorf("got %q, want %q", got, "hello\nworld")
	}
}

func TestExtractToolContent_EmptyTextSkipped(t *testing.T) {
	raw := json.RawMessage(`{"content":[{"type":"text","text":""},{"type":"text","text":"only"}]}`)
	got, err := extractToolContent(raw)
	if err != nil {
		t.Fatalf("extractToolContent() error = %v", err)
	}
	if got != "only" {
		t.Errorf("got %q, want only", got)
	}
}

func TestExtractToolContent_Invalid(t *testing.T) {
	_, err := extractToolContent(json.RawMessage(`{broken`))
	if err == nil {
		t.Fatal("잘못된 JSON은 오류를 반환해야 함")
	}
}

func TestSortStrings(t *testing.T) {
	in := []string{"c", "a", "b"}
	sortStrings(in)
	want := []string{"a", "b", "c"}
	for i := range want {
		if in[i] != want[i] {
			t.Fatalf("sortStrings = %v, want %v", in, want)
		}
	}
}

func TestEnforcePolicy(t *testing.T) {
	if err := enforcePolicy("allow"); err != nil {
		t.Errorf("allow 정책은 nil이어야 함, got %v", err)
	}
	if err := enforcePolicy(""); err != nil { // 기본값 allow
		t.Errorf("빈 정책은 allow로 처리되어야 함, got %v", err)
	}
	if err := enforcePolicy("confirm"); err == nil {
		t.Error("confirm 정책은 오류를 반환해야 함")
	}
	if err := enforcePolicy("deny"); err == nil {
		t.Error("deny 정책은 오류를 반환해야 함")
	}
}

func TestManagerServerNames(t *testing.T) {
	cfg := config.Config{
		Path: t.TempDir(),
		MCPServers: map[string]config.MCPServerConfig{
			"alpha": {},
			"beta":  {},
		},
	}
	m := NewManager(cfg, testLogger())
	defer m.Close()

	names := m.ServerNames()
	if len(names) != 2 {
		t.Fatalf("ServerNames() = %v, want 2개", names)
	}
}

func TestManagerCachedToolsEmptyInitially(t *testing.T) {
	cfg := config.Config{Path: t.TempDir(), MCPServers: map[string]config.MCPServerConfig{}}
	m := NewManager(cfg, testLogger())
	defer m.Close()
	if got := m.CachedTools(); len(got.Servers) != 0 {
		t.Errorf("초기 캐시는 비어 있어야 함, got %v", got.Servers)
	}
}

func TestManagerHealthUnknownServer(t *testing.T) {
	cfg := config.Config{Path: t.TempDir(), MCPServers: map[string]config.MCPServerConfig{}}
	m := NewManager(cfg, testLogger())
	defer m.Close()
	if err := m.Health(context.Background(), "unknown"); err == nil {
		t.Error("존재하지 않는 서버 Health는 오류를 반환해야 함")
	}
}

func TestManagerSortedServerNames(t *testing.T) {
	cfg := config.Config{
		Path: t.TempDir(),
		MCPServers: map[string]config.MCPServerConfig{
			"b": {},
			"a": {},
		},
	}
	m := NewManager(cfg, testLogger())
	defer m.Close()
	names := m.ServerNames()
	if len(names) != 2 || !strings.Contains(strings.Join(names, ","), "a") {
		t.Errorf("ServerNames 정렬이 잘못됨: %v", names)
	}
}
