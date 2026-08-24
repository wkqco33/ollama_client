package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ollama_client/internal/config"
	"ollama_client/internal/tools"
)

// fakeMCPClient는 mcpClient 인터페이스의 테스트용 페이크.
type fakeMCPClient struct {
	tools       []ToolInfo
	listErr     error
	callContent string
	callErr     error
	closed      bool
	listCalls   int
}

func (f *fakeMCPClient) Initialize(ctx context.Context) error { return nil }
func (f *fakeMCPClient) ListTools(ctx context.Context) ([]ToolInfo, error) {
	f.listCalls++
	return f.tools, f.listErr
}
func (f *fakeMCPClient) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	return f.callContent, f.callErr
}
func (f *fakeMCPClient) Close() error { f.closed = true; return nil }

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &Manager{
		Config: config.Config{
			Path:      t.TempDir(),
			MCPPolicy: "allow",
			MCPServers: map[string]config.MCPServerConfig{
				"srv": {},
			},
		},
		Logger:    testLogger(),
		CachePath: filepath.Join(t.TempDir(), "mcp_cache.json"),
		clients:   map[string]mcpClient{},
		ctx:       ctx,
		cancel:    cancel,
	}
}

func testToolInfo(name string) ToolInfo {
	return ToolInfo{
		Name:        name,
		Description: "desc " + name,
		InputSchema: map[string]any{"type": "object"},
	}
}

// ─── ListTools / CallTool / Health ────────────────────────────────────────────

func TestListTools_UsesInjectedClientAndCaches(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{tools: []ToolInfo{testToolInfo("tool_a")}}
	m.clients["srv"] = fake

	got, err := m.ListTools(context.Background(), "srv")
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	if len(got) != 1 || got[0].Name != "tool_a" {
		t.Errorf("ListTools() = %+v", got)
	}
	// 캐시에 저장되어야 함
	cache := m.CachedTools()
	if len(cache.Servers["srv"]) != 1 {
		t.Errorf("캐시에 저장되지 않음: %+v", cache.Servers)
	}
}

func TestCallTool_ReturnsContent(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{callContent: "result"}
	m.clients["srv"] = fake

	got, err := m.CallTool(context.Background(), "srv", "tool", map[string]any{"k": "v"})
	if err != nil {
		t.Fatalf("CallTool() error = %v", err)
	}
	if got != "result" {
		t.Errorf("CallTool() = %q, want result", got)
	}
}

func TestCallTool_InvalidatesOnError(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{callErr: os.ErrClosed}
	m.clients["srv"] = fake

	if _, err := m.CallTool(context.Background(), "srv", "n", nil); err == nil {
		t.Fatal("오류 시 CallTool()이 오류를 반환해야 함")
	}
	if _, ok := m.clients["srv"]; ok {
		t.Error("오류 시 클라이언트가 무효화되어야 함")
	}
	if !fake.closed {
		t.Error("무효화 시 클라이언트가 닫혀야 함")
	}
}

func TestHealth_ProbesWithListTools(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{tools: []ToolInfo{testToolInfo("x")}}
	m.clients["srv"] = fake

	if err := m.Health(context.Background(), "srv"); err != nil {
		t.Fatalf("Health() error = %v", err)
	}
	if fake.listCalls != 1 {
		t.Errorf("listCalls = %d, want 1", fake.listCalls)
	}
}

func TestHealth_UnknownServer(t *testing.T) {
	m := newTestManager(t)
	if err := m.Health(context.Background(), "nope"); err == nil {
		t.Fatal("미등록 서버 Health는 오류를 반환해야 함")
	}
}

// ─── getClient / invalidate ───────────────────────────────────────────────────

func TestGetClient_ReturnsCachedInstance(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{tools: []ToolInfo{testToolInfo("a")}}
	m.clients["srv"] = fake

	c, err := m.getClient(context.Background(), "srv")
	if err != nil {
		t.Fatalf("getClient() error = %v", err)
	}
	if c != fake {
		t.Error("캐시된 클라이언트 인스턴스를 그대로 반환해야 함")
	}
}

func TestGetClient_UnknownServer(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.getClient(context.Background(), "nope"); err == nil {
		t.Fatal("미등록 서버 getClient는 오류를 반환해야 함")
	}
}

func TestInvalidate_RemovesAndCloses(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{}
	m.clients["srv"] = fake

	m.invalidate("srv")
	if _, ok := m.clients["srv"]; ok {
		t.Error("invalidate 후 클라이언트가 남아 있음")
	}
	if !fake.closed {
		t.Error("invalidate가 클라이언트를 닫아야 함")
	}
}

// ─── 캐시 ─────────────────────────────────────────────────────────────────────

func TestCacheSaveLoadRoundTrip(t *testing.T) {
	m := newTestManager(t)
	if err := m.saveToolsToCache("srv", []ToolInfo{testToolInfo("a"), testToolInfo("b")}); err != nil {
		t.Fatalf("saveToolsToCache() error = %v", err)
	}
	cache := m.CachedTools()
	if len(cache.Servers["srv"]) != 2 {
		t.Errorf("CachedTools() = %+v", cache.Servers)
	}
	if cache.Servers["srv"][1].Name != "b" {
		t.Errorf("캐시 순서 유실")
	}
}

func TestCachedTools_MissingFileReturnsEmpty(t *testing.T) {
	m := newTestManager(t)
	if got := m.CachedTools(); len(got.Servers) != 0 {
		t.Errorf("캐시 없으면 빈 맵이어야 함: %v", got.Servers)
	}
}

// ─── ToolAdapters / adapter ───────────────────────────────────────────────────

func TestToolAdapters_FromCache(t *testing.T) {
	m := newTestManager(t)
	if err := m.saveToolsToCache("srv", []ToolInfo{testToolInfo("a")}); err != nil {
		t.Fatal(err)
	}

	adapters := m.ToolAdapters(context.Background())
	if len(adapters) != 1 {
		t.Fatalf("ToolAdapters() = %d, want 1", len(adapters))
	}
	spec := adapters[0].Spec()
	if spec.Name != "mcp_srv_a" {
		t.Errorf("Spec().Name = %q, want mcp_srv_a", spec.Name)
	}
	if spec.Source != "mcp:srv" {
		t.Errorf("Spec().Source = %q, want mcp:srv", spec.Source)
	}
}

// ─── discoverServers ──────────────────────────────────────────────────────────

func TestDiscoverServers_ReadsInjectedClaudeConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "claude_desktop_config.json")
	content := `{"mcpServers":{"discovered":{"command":"echo","args":["hi"]}}}`
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m := &Manager{
		Config:            config.Config{MCPServers: map[string]config.MCPServerConfig{}},
		Logger:            testLogger(),
		CachePath:         filepath.Join(dir, "cache.json"),
		clients:           map[string]mcpClient{},
		ctx:               ctx,
		cancel:            cancel,
		claudeConfigPaths: []string{cfgPath},
	}
	m.discoverServers()

	if _, ok := m.Config.MCPServers["discovered"]; !ok {
		t.Fatalf("discoverServers()가 Claude 설정에서 서버를 발견하지 못함: %+v", m.Config.MCPServers)
	}
	if m.Config.MCPServers["discovered"].Command != "echo" {
		t.Errorf("discovered command = %q, want echo", m.Config.MCPServers["discovered"].Command)
	}
}

func TestDiscoverServers_DoesNotOverrideExisting(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "claude_desktop_config.json")
	content := `{"mcpServers":{"srv":{"command":"from-claude"}}}`
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m := &Manager{
		Config:            config.Config{MCPServers: map[string]config.MCPServerConfig{"srv": {Command: "from-config"}}},
		Logger:            testLogger(),
		CachePath:         filepath.Join(dir, "cache.json"),
		clients:           map[string]mcpClient{},
		ctx:               ctx,
		cancel:            cancel,
		claudeConfigPaths: []string{cfgPath},
	}
	m.discoverServers()

	if m.Config.MCPServers["srv"].Command != "from-config" {
		t.Errorf("기존 설정이 덮어써짐: %+v", m.Config.MCPServers["srv"])
	}
}

func TestAdapter_CallRoutesThroughManager(t *testing.T) {
	m := newTestManager(t)
	fake := &fakeMCPClient{callContent: "from adapter"}
	m.clients["srv"] = fake
	if err := m.saveToolsToCache("srv", []ToolInfo{testToolInfo("a")}); err != nil {
		t.Fatal(err)
	}

	adapters := m.ToolAdapters(context.Background())
	res, err := adapters[0].Call(context.Background(), tools.Invocation{RawArgs: map[string]any{"k": "v"}})
	if err != nil {
		t.Fatalf("adapter.Call() error = %v", err)
	}
	if res.Content != "from adapter" {
		t.Errorf("adapter.Call() = %q, want from adapter", res.Content)
	}
	if res.Meta["server"] != "srv" {
		t.Errorf("Meta.server = %v", res.Meta["server"])
	}
}
