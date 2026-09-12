package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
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

// mcpClient 는 stdio/SSE 트랜스포트 공통 인터페이스.
type mcpClient interface {
	Initialize(ctx context.Context) error
	ListTools(ctx context.Context) ([]ToolInfo, error)
	CallTool(ctx context.Context, name string, args map[string]any) (string, error)
	Close() error
}

type Manager struct {
	Config    config.Config
	Logger    *slog.Logger
	CachePath string
	mu        sync.Mutex
	clients   map[string]mcpClient
	ctx       context.Context
	cancel    context.CancelFunc
	// claudeConfigPaths는 discoverServers가 읽을 Claude 설정 파일 후보 경로. 테스트에서 주입한다.
	claudeConfigPaths []string
}

func NewManager(cfg config.Config, logger *slog.Logger) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		Config:    cfg,
		Logger:    logger,
		CachePath: config.DefaultMCPCachePath(cfg.Path),
		clients:   map[string]mcpClient{},
		ctx:       ctx,
		cancel:    cancel,
	}
	m.discoverServers()
	return m
}

func (m *Manager) discoverServers() {
	var configPath string
	home, _ := os.UserHomeDir()

	paths := m.claudeConfigPaths
	if len(paths) == 0 {
		paths = []string{
			filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json"),
			filepath.Join(home, ".config", "Claude", "claude_desktop_config.json"),
		}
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

	toolsList, err := client.ListTools(ctx)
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
	content, err := client.CallTool(ctx, toolName, args)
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
	_, err = client.ListTools(ctx)
	if err != nil {
		m.invalidate(serverName)
	}
	return err
}

func (m *Manager) Close() {
	m.cancel()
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

// ─── stdio 클라이언트 ────────────────────────────────────────────────────────

type stdioClient struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	reader   *bufio.Reader
	logger   *slog.Logger
	requests atomic.Int64
	mu       sync.Mutex
}

func newStdioClient(ctx context.Context, server config.MCPServerConfig, logger *slog.Logger) (*stdioClient, error) {
	if strings.TrimSpace(server.Command) == "" {
		return nil, apperrors.New(apperrors.KindConfig, "mcp.newStdioClient", "MCP command가 비어 있습니다", nil)
	}

	cmd := exec.CommandContext(ctx, server.Command, server.Args...)
	cmd.Env = os.Environ()
	for key, value := range server.Env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, apperrors.New(apperrors.KindIO, "mcp.newStdioClient", "MCP stdin을 열지 못했습니다", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, apperrors.New(apperrors.KindIO, "mcp.newStdioClient", "MCP stdout을 열지 못했습니다", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, apperrors.New(apperrors.KindIO, "mcp.newStdioClient", "MCP 프로세스를 시작하지 못했습니다", err)
	}

	return &stdioClient{
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReader(stdout),
		logger: logger,
	}, nil
}

func (c *stdioClient) Close() error {
	_ = c.stdin.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	_ = c.cmd.Wait()
	return nil
}

func (c *stdioClient) Initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo": map[string]any{
			"name":    "ollama-client",
			"version": "0.1.0",
		},
		"capabilities": map[string]any{},
	}
	if _, err := c.request(ctx, "initialize", params); err != nil {
		return err
	}
	_, err := c.notify("notifications/initialized", map[string]any{})
	return err
}

func (c *stdioClient) ListTools(ctx context.Context) ([]ToolInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, err := c.request(ctx, "tools/list", map[string]any{})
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

func (c *stdioClient) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, err := c.request(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return "", err
	}
	return extractToolContent(result)
}

func (c *stdioClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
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
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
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

func (c *stdioClient) notify(method string, params any) (json.RawMessage, error) {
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

func (c *stdioClient) send(v any) error {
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

func (c *stdioClient) read() (rpcResponse, error) {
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

// ─── SSE 클라이언트 ──────────────────────────────────────────────────────────

type sseClient struct {
	baseURL    string
	postURL    string
	httpClient *http.Client
	logger     *slog.Logger
	requests   atomic.Int64
	pendingMu  sync.Mutex
	pending    map[int64]chan rpcResponse
	ctx        context.Context
	cancel     context.CancelFunc
	headers    map[string]string
}

func newSSEClient(ctx context.Context, server config.MCPServerConfig, logger *slog.Logger) (*sseClient, error) {
	baseURL := strings.TrimRight(server.URL, "/")
	if baseURL == "" {
		return nil, apperrors.New(apperrors.KindConfig, "mcp.newSSEClient", "MCP url이 비어 있습니다", nil)
	}

	sseCtx, cancel := context.WithCancel(ctx)
	c := &sseClient{
		baseURL:    baseURL,
		httpClient: &http.Client{},
		logger:     logger,
		pending:    map[int64]chan rpcResponse{},
		ctx:        sseCtx,
		cancel:     cancel,
		headers:    server.Headers,
	}

	endpointCh := make(chan string, 1)
	errCh := make(chan error, 1)

	go c.readSSE(endpointCh, errCh)

	select {
	case ep := <-endpointCh:
		c.postURL = c.resolveURL(ep)
	case err := <-errCh:
		cancel()
		return nil, apperrors.New(apperrors.KindIO, "mcp.newSSEClient", "SSE endpoint를 수신하지 못했습니다", err)
	case <-sseCtx.Done():
		cancel()
		return nil, apperrors.New(apperrors.KindIO, "mcp.newSSEClient", "SSE 연결이 취소됐습니다", nil)
	}

	return c, nil
}

// readSSE 는 SSE 스트림을 읽어 endpoint 이벤트와 message 이벤트를 처리하는 고루틴.
func (c *sseClient) readSSE(endpointCh chan<- string, initErrCh chan<- error) {
	url := c.baseURL
	if !strings.HasSuffix(strings.ToLower(url), "/sse") {
		url = url + "/sse"
	}
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, url, nil)
	if err != nil {
		if initErrCh != nil {
			initErrCh <- err
		}
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")

	for k, v := range c.headers {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if initErrCh != nil {
			initErrCh <- err
		}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("SSE 연결 실패: HTTP %d", resp.StatusCode)
		if initErrCh != nil {
			initErrCh <- err
		}
		return
	}

	scanner := bufio.NewScanner(resp.Body)
	var eventType, dataLines string
	endpointSent := false

	for scanner.Scan() {
		line := scanner.Text()

		if line == "" {
			// 이벤트 경계: 수집된 이벤트 처리
			if dataLines != "" {
				data := strings.TrimSpace(dataLines)
				switch eventType {
				case "endpoint":
					if !endpointSent {
						endpointSent = true
						if endpointCh != nil {
							endpointCh <- data
						}
					}
				case "message", "":
					var rpcResp rpcResponse
					if err := json.Unmarshal([]byte(data), &rpcResp); err == nil {
						c.dispatch(rpcResp)
					}
				}
			}
			eventType = ""
			dataLines = ""
			continue
		}

		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			chunk := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if dataLines == "" {
				dataLines = chunk
			} else {
				dataLines += "\n" + chunk
			}
		}
	}

	// SSE 연결 종료 시 남은 pending 요청에 에러 전파
	c.failPending(apperrors.New(apperrors.KindIO, "mcp.readSSE", "SSE 연결이 끊어졌습니다", scanner.Err()))
}

func (c *sseClient) dispatch(resp rpcResponse) {
	c.pendingMu.Lock()
	ch, ok := c.pending[resp.ID]
	if ok {
		delete(c.pending, resp.ID)
	}
	c.pendingMu.Unlock()
	if ok {
		ch <- resp
	}
}

func (c *sseClient) failPending(err error) {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	for id, ch := range c.pending {
		ch <- rpcResponse{
			Error: &rpcError{Code: -32000, Message: err.Error()},
		}
		delete(c.pending, id)
	}
}

func (c *sseClient) resolveURL(ref string) string {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return c.baseURL + ref
	}
	rel, err := url.Parse(ref)
	if err != nil {
		return c.baseURL + ref
	}
	return base.ResolveReference(rel).String()
}

func (c *sseClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.requests.Add(1)
	ch := make(chan rpcResponse, 1)

	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	req := rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}
	body, err := json.Marshal(req)
	if err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, apperrors.New(apperrors.KindInternal, "mcp.sseClient.request", "요청 직렬화 실패", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.postURL, bytes.NewReader(body))
	if err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, apperrors.New(apperrors.KindIO, "mcp.sseClient.request", "HTTP 요청 생성 실패", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	for k, v := range c.headers {
		httpReq.Header.Set(k, v)
	}

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, apperrors.New(apperrors.KindIO, "mcp.sseClient.request", "MCP POST 요청 실패", err)
	}
	httpResp.Body.Close()

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, apperrors.New(apperrors.KindTool, "mcp.sseClient.request", "MCP 오류: "+resp.Error.Message, nil)
		}
		return resp.Result, nil
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, apperrors.New(apperrors.KindIO, "mcp.sseClient.request", "호출 컨텍스트가 만료되었습니다", ctx.Err())
	case <-c.ctx.Done():
		return nil, apperrors.New(apperrors.KindIO, "mcp.sseClient.request", "요청이 취소됐습니다", nil)
	}
}

func (c *sseClient) Initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": "2024-11-05",
		"clientInfo": map[string]any{
			"name":    "ollama-client",
			"version": "0.1.0",
		},
		"capabilities": map[string]any{},
	}
	if _, err := c.request(ctx, "initialize", params); err != nil {
		return err
	}
	// notifications/initialized 는 응답 없는 알림이므로 별도 POST
	notif := rpcRequest{
		JSONRPC: "2.0",
		Method:  "notifications/initialized",
		Params:  map[string]any{},
	}
	body, _ := json.Marshal(notif)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.postURL, bytes.NewReader(body))
	if err != nil {
		return nil //nolint:nilerr // 초기화 알림은 best-effort라 실패해도 무시한다
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil //nolint:nilerr // 초기화 알림은 best-effort라 실패해도 무시한다
	}
	_ = resp.Body.Close()
	return nil
}

func (c *sseClient) ListTools(ctx context.Context) ([]ToolInfo, error) {
	result, err := c.request(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	payload := struct {
		Tools []ToolInfo `json:"tools"`
	}{}
	if err := json.Unmarshal(result, &payload); err != nil {
		return nil, apperrors.New(apperrors.KindTool, "mcp.sseClient.ListTools", "tools/list 응답 해석 실패", err)
	}
	return payload.Tools, nil
}

func (c *sseClient) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	result, err := c.request(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return "", err
	}
	return extractToolContent(result)
}

func (c *sseClient) Close() error {
	c.cancel()
	return nil
}

// ─── 공통 헬퍼 ───────────────────────────────────────────────────────────────

func extractToolContent(result json.RawMessage) (string, error) {
	payload := struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}{}
	if err := json.Unmarshal(result, &payload); err != nil {
		return "", apperrors.New(apperrors.KindTool, "mcp.extractToolContent", "tools/call 응답 해석 실패", err)
	}
	parts := make([]string, 0, len(payload.Content))
	for _, item := range payload.Content {
		if item.Text != "" {
			parts = append(parts, item.Text)
		}
	}
	return strings.Join(parts, "\n"), nil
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

func (m *Manager) getClient(ctx context.Context, serverName string) (mcpClient, error) {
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

	logger := m.Logger.With("mcp_server", serverName)
	transport := strings.ToLower(strings.TrimSpace(server.Transport))
	if transport == "" && server.URL != "" && server.Command == "" {
		transport = "sse"
	}

	var (
		c   mcpClient
		err error
	)
	switch transport {
	case "sse":
		// SSE 연결은 Manager 수명과 동일한 컨텍스트 사용 (per-call ctx에 묶이면 안 됨)
		c, err = newSSEClient(m.ctx, server, logger)
	default:
		c, err = newStdioClient(ctx, server, logger)
	}
	if err != nil {
		return nil, err
	}
	if err := c.Initialize(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}

	m.mu.Lock()
	m.clients[serverName] = c
	m.mu.Unlock()
	return c, nil
}

func (m *Manager) invalidate(serverName string) {
	m.mu.Lock()
	c := m.clients[serverName]
	delete(m.clients, serverName)
	m.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}
