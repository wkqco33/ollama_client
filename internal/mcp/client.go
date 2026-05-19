package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
	"ollama_client/internal/tools"
)

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type ToolInfo struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type Cache struct {
	Servers map[string][]ToolInfo `json:"servers"`
}

type Manager struct {
	Config    config.Config
	Logger    *slog.Logger
	CachePath string
	mu        sync.Mutex
	clients   map[string]*client
}

func NewManager(cfg config.Config, logger *slog.Logger) *Manager {
	m := &Manager{
		Config:    cfg,
		Logger:    logger,
		CachePath: config.DefaultMCPCachePath(cfg.Path),
		clients:   map[string]*client{},
	}
	m.discoverServers()
	return m
}

func (m *Manager) discoverServers() {
	var configPath string
	home, _ := os.UserHomeDir()
	
	// OS별 Claude Desktop MCP 설정 경로 (일반적인 위치)
	// Windows: %APPDATA%\Claude\claude_desktop_config.json
	// macOS: ~/Library/Application Support/Claude/claude_desktop_config.json
	// Linux: ~/.config/Claude/claude_desktop_config.json (비공식이나 관례적)
	
	paths := []string{
		filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json"),
		filepath.Join(home, ".config", "Claude", "claude_desktop_config.json"),
	}
	
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			configPath = p
			break
		}
	}

	if configPath == "" {
		return
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return
	}

	var payload struct {
		MCPServers map[string]config.MCPServerConfig `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return
	}

	if m.Config.MCPServers == nil {
		m.Config.MCPServers = make(map[string]config.MCPServerConfig)
	}

	for name, cfg := range payload.MCPServers {
		if _, exists := m.Config.MCPServers[name]; !exists {
			m.Logger.Debug("discovered MCP server from Claude config", "server", name)
			m.Config.MCPServers[name] = cfg
		}
	}
}

func (m *Manager) ServerNames() []string {
	names := make([]string, 0, len(m.Config.MCPServers))
	for name := range m.Config.MCPServers {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		pi := m.Config.MCPServers[names[i]].Priority
		pj := m.Config.MCPServers[names[j]].Priority
		if pi != pj {
			return pi > pj
		}
		return names[i] < names[j]
	})
	return names
}

func (m *Manager) ListTools(ctx context.Context, serverName string) ([]ToolInfo, error) {
	if err := enforcePolicy(m.Config.MCPPolicy); err != nil {
		return nil, err
	}
	client, err := m.getClient(ctx, serverName)
	if err != nil {
		return nil, err
	}

	toolsList, err := client.ListTools()
	if err != nil {
		m.invalidate(serverName)
		return nil, err
	}
	if err := m.saveToolsToCache(serverName, toolsList); err != nil {
		m.Logger.Debug("mcp cache save failed", "error", err)
	}
	return toolsList, nil
}

func (m *Manager) CallTool(ctx context.Context, serverName, toolName string, args map[string]any) (string, error) {
	if err := enforcePolicy(m.Config.MCPPolicy); err != nil {
		return "", err
	}
	client, err := m.getClient(ctx, serverName)
	if err != nil {
		return "", err
	}
	content, err := client.CallTool(toolName, args)
	if err != nil {
		m.invalidate(serverName)
	}
	return content, err
}

func (m *Manager) CachedTools() Cache {
	data, err := os.ReadFile(m.CachePath)
	if err != nil {
		return Cache{Servers: map[string][]ToolInfo{}}
	}
	cache := Cache{Servers: map[string][]ToolInfo{}}
	if err := json.Unmarshal(data, &cache); err != nil {
		return Cache{Servers: map[string][]ToolInfo{}}
	}
	if cache.Servers == nil {
		cache.Servers = map[string][]ToolInfo{}
	}
	return cache
}

func (m *Manager) saveToolsToCache(serverName string, toolInfos []ToolInfo) error {
	cache := m.CachedTools()
	cache.Servers[serverName] = toolInfos
	if err := os.MkdirAll(filepath.Dir(m.CachePath), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.CachePath, append(payload, '\n'), 0o644)
}

func (m *Manager) ToolAdapters(ctx context.Context) []tools.Tool {
	cache := m.CachedTools()
	adapted := make([]tools.Tool, 0)
	for _, serverName := range m.ServerNames() {
		toolInfos, ok := cache.Servers[serverName]
		if !ok {
			fetched, err := m.ListTools(ctx, serverName)
			if err != nil {
				m.Logger.Debug("mcp tool discovery failed", "server", serverName, "error", err)
				continue
			}
			toolInfos = fetched
		}
		for _, info := range toolInfos {
			adapted = append(adapted, adapter{
				manager:    m,
				serverName: serverName,
				toolInfo:   info,
			})
		}
	}
	return adapted
}

func (m *Manager) Health(ctx context.Context, serverName string) error {
	if err := enforcePolicy(m.Config.MCPPolicy); err != nil {
		return err
	}
	client, err := m.getClient(ctx, serverName)
	if err != nil {
		return err
	}
	_, err = client.ListTools()
	if err != nil {
		m.invalidate(serverName)
	}
	return err
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, client := range m.clients {
		_ = client.Close()
		delete(m.clients, name)
	}
}

type adapter struct {
	manager    *Manager
	serverName string
	toolInfo   ToolInfo
}

func (a adapter) Spec() tools.Spec {
	return tools.Spec{
		Name:        "mcp_" + a.serverName + "_" + a.toolInfo.Name,
		Description: a.toolInfo.Description,
		InputSchema: a.toolInfo.InputSchema,
		Source:      "mcp:" + a.serverName,
	}
}

func (a adapter) Call(ctx context.Context, inv tools.Invocation) (tools.Result, error) {
	content, err := a.manager.CallTool(ctx, a.serverName, a.toolInfo.Name, inv.RawArgs)
	if err != nil {
		return tools.Result{}, err
	}
	return tools.Result{
		Content: content,
		Meta: map[string]any{
			"server": a.serverName,
		},
	}, nil
}

type client struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	reader   *bufio.Reader
	logger   *slog.Logger
	requests atomic.Int64
	mu       sync.Mutex
}

func newClient(ctx context.Context, server config.MCPServerConfig, logger *slog.Logger) (*client, error) {
	if strings.TrimSpace(server.Command) == "" {
		return nil, apperrors.New(apperrors.KindConfig, "mcp.newClient", "MCP command가 비어 있습니다", nil)
	}

	cmd := exec.CommandContext(ctx, server.Command, server.Args...)
	cmd.Env = os.Environ()
	for key, value := range server.Env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, apperrors.New(apperrors.KindIO, "mcp.newClient", "MCP stdin을 열지 못했습니다", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, apperrors.New(apperrors.KindIO, "mcp.newClient", "MCP stdout을 열지 못했습니다", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, apperrors.New(apperrors.KindIO, "mcp.newClient", "MCP 프로세스를 시작하지 못했습니다", err)
	}

	return &client{
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReader(stdout),
		logger: logger,
	}, nil
}

func (c *client) Close() error {
	_ = c.stdin.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.cmd.Wait()
	return nil
}

func (c *client) Initialize() error {
	params := map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo": map[string]any{
			"name":    "ollama-client",
			"version": "0.1.0",
		},
		"capabilities": map[string]any{},
	}
	if _, err := c.request("initialize", params); err != nil {
		return err
	}
	_, err := c.notify("notifications/initialized", map[string]any{})
	return err
}

func (c *client) ListTools() ([]ToolInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, err := c.request("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	payload := struct {
		Tools []ToolInfo `json:"tools"`
	}{}
	if err := json.Unmarshal(result, &payload); err != nil {
		return nil, apperrors.New(apperrors.KindTool, "mcp.ListTools", "MCP tools/list 응답을 해석하지 못했습니다", err)
	}
	return payload.Tools, nil
}

func (c *client) CallTool(name string, args map[string]any) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, err := c.request("tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return "", err
	}
	payload := struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}{}
	if err := json.Unmarshal(result, &payload); err != nil {
		return "", apperrors.New(apperrors.KindTool, "mcp.CallTool", "MCP tools/call 응답을 해석하지 못했습니다", err)
	}
	parts := make([]string, 0, len(payload.Content))
	for _, item := range payload.Content {
		if item.Text != "" {
			parts = append(parts, item.Text)
		}
	}
	return strings.Join(parts, "\n"), nil
}

func (c *client) request(method string, params any) (json.RawMessage, error) {
	id := c.requests.Add(1)
	req := rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}
	if err := c.send(req); err != nil {
		return nil, err
	}
	resp, err := c.read()
	if err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return nil, apperrors.New(apperrors.KindTool, "mcp.request", "MCP 오류: "+resp.Error.Message, nil)
	}
	return resp.Result, nil
}

func (c *client) notify(method string, params any) (json.RawMessage, error) {
	req := rpcRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	}
	if err := c.send(req); err != nil {
		return nil, err
	}
	return nil, nil
}

func (c *client) send(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "mcp.send", "MCP 요청을 직렬화하지 못했습니다", err)
	}
	packet := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	if _, err := io.WriteString(c.stdin, packet); err != nil {
		return apperrors.New(apperrors.KindIO, "mcp.send", "MCP 요청을 쓰지 못했습니다", err)
	}
	return nil
}

func (c *client) read() (rpcResponse, error) {
	length := 0
	for {
		line, err := c.reader.ReadString('\n')
		if err != nil {
			return rpcResponse{}, apperrors.New(apperrors.KindIO, "mcp.read", "MCP 헤더를 읽지 못했습니다", err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			_, err := fmt.Sscanf(line, "Content-Length: %d", &length)
			if err != nil {
				_, err = fmt.Sscanf(line, "content-length: %d", &length)
				if err != nil {
					return rpcResponse{}, apperrors.New(apperrors.KindIO, "mcp.read", "MCP Content-Length를 해석하지 못했습니다", err)
				}
			}
		}
	}
	if length <= 0 {
		return rpcResponse{}, apperrors.New(apperrors.KindIO, "mcp.read", "MCP 응답 길이가 비어 있습니다", nil)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(c.reader, body); err != nil {
		return rpcResponse{}, apperrors.New(apperrors.KindIO, "mcp.read", "MCP 응답 본문을 읽지 못했습니다", err)
	}
	resp := rpcResponse{}
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&resp); err != nil {
		return rpcResponse{}, apperrors.New(apperrors.KindIO, "mcp.read", "MCP 응답 JSON을 해석하지 못했습니다", err)
	}
	return resp, nil
}

func sortStrings(items []string) {
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j] < items[i] {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
}

func enforcePolicy(policy string) error {
	switch config.NormalizePolicy(policy) {
	case "allow":
		return nil
	case "confirm":
		return apperrors.New(apperrors.KindTool, "mcp.enforcePolicy", "mcp 도구는 현재 승인 필요 모드입니다", nil)
	default:
		return apperrors.New(apperrors.KindTool, "mcp.enforcePolicy", "mcp 도구는 현재 차단되어 있습니다", nil)
	}
}

func (m *Manager) getClient(ctx context.Context, serverName string) (*client, error) {
	m.mu.Lock()
	existing := m.clients[serverName]
	m.mu.Unlock()
	if existing != nil {
		return existing, nil
	}

	server, ok := m.Config.MCPServers[serverName]
	if !ok {
		return nil, apperrors.New(apperrors.KindConfig, "mcp.getClient", "등록되지 않은 MCP 서버입니다: "+serverName, nil)
	}
	client, err := newClient(ctx, server, m.Logger.With("mcp_server", serverName))
	if err != nil {
		return nil, err
	}
	if err := client.Initialize(); err != nil {
		_ = client.Close()
		return nil, err
	}
	m.mu.Lock()
	m.clients[serverName] = client
	m.mu.Unlock()
	return client, nil
}

func (m *Manager) invalidate(serverName string) {
	m.mu.Lock()
	client := m.clients[serverName]
	delete(m.clients, serverName)
	m.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
}
