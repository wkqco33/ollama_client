package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
)

type Spec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
	Source      string         `json:"source,omitempty"`
}

type Result struct {
	Content string         `json:"content"`
	Meta    map[string]any `json:"meta,omitempty"`
}

type Invocation struct {
	RawArgs  map[string]any
	Config   config.Config
	WorkDir  string
	Logger   *slog.Logger
	TraceID  string
	ToolName string
}

type Tool interface {
	Spec() Spec
	Call(context.Context, Invocation) (Result, error)
}

type Registry struct {
	tools map[string]Tool
}

func NewRegistry(toolList ...Tool) *Registry {
	items := make(map[string]Tool, len(toolList))
	for _, tool := range toolList {
		items[tool.Spec().Name] = tool
	}
	return &Registry{tools: items}
}

func (r *Registry) Add(tool Tool) {
	if r.tools == nil {
		r.tools = map[string]Tool{}
	}
	r.tools[tool.Spec().Name] = tool
}

func (r *Registry) Get(name string) (Tool, bool) {
	resolved, ok := r.ResolveName(name)
	if !ok {
		return nil, false
	}
	tool, ok := r.tools[resolved]
	return tool, ok
}

func (r *Registry) ResolveName(name string) (string, bool) {
	if _, ok := r.tools[name]; ok {
		return name, true
	}
	target := normalizeToolName(name)
	for candidate := range r.tools {
		if normalizeToolName(candidate) == target {
			return candidate, true
		}
	}
	for candidate := range r.tools {
		norm := normalizeToolName(candidate)
		if strings.Contains(norm, target) || strings.Contains(target, norm) {
			return candidate, true
		}
	}
	return "", false
}

func (r *Registry) Spec(name string) (Spec, bool) {
	resolved, ok := r.ResolveName(name)
	if !ok {
		return Spec{}, false
	}
	return r.tools[resolved].Spec(), true
}

func (r *Registry) Specs() []Spec {
	out := make([]Spec, 0, len(r.tools))
	for _, tool := range r.tools {
		out = append(out, tool.Spec())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func (r *Registry) Run(ctx context.Context, name string, inv Invocation) (Result, error) {
	resolved, ok := r.ResolveName(name)
	if !ok {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.Registry.Run", "등록되지 않은 도구입니다: "+name, nil)
	}
	tool := r.tools[resolved]

	start := time.Now()
	result, err := tool.Call(ctx, inv)
	duration := time.Since(start)
	if err != nil {
		inv.Logger.Error("tool failed",
			"tool", resolved,
			"duration_ms", duration.Milliseconds(),
			"error", err,
		)
		return Result{}, err
	}

	inv.Logger.Debug("tool completed",
		"tool", resolved,
		"duration_ms", duration.Milliseconds(),
		"result_chars", len(result.Content),
	)
	return result, nil
}

func DecodeArgs(raw map[string]any, dst any) error {
	payload, err := json.Marshal(raw)
	if err != nil {
		return apperrors.New(apperrors.KindTool, "tools.DecodeArgs", "도구 인자를 직렬화하지 못했습니다", err)
	}

	if err := json.NewDecoder(strings.NewReader(string(payload))).Decode(dst); err != nil {
		return apperrors.New(apperrors.KindTool, "tools.DecodeArgs", "도구 인자 형식이 올바르지 않습니다", err)
	}
	return nil
}

func normalizeToolName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func Builtin(config config.Config) []Tool {
	return []Tool{
		FileReadTool{},
		FileWriteTool{},
		GrepSearchTool{},
		ShellRunTool{},
		HTTPFetchTool{},
	}
}

type FileReadTool struct{}

type fileReadArgs struct {
	Path      string `json:"path"`
	Filename  string `json:"filename"`
	File      string `json:"file"`
	MaxBytes  int    `json:"max_bytes"`
	LineStart int    `json:"line_start"`
	StartLine int    `json:"start_line"`
	LineEnd   int    `json:"line_end"`
	EndLine   int    `json:"end_line"`
	Count     int    `json:"count"`
	Lines     int    `json:"lines"`
	NumLines  int    `json:"num_lines"`
}

func (FileReadTool) Spec() Spec {
	return Spec{
		Name:        "file_read",
		Description: "작업 디렉터리 내부 파일을 읽거나 디렉터리 목록을 조회합니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":       map[string]any{"type": "string"},
				"max_bytes":  map[string]any{"type": "integer", "default": 4000},
				"line_start": map[string]any{"type": "integer"},
				"line_end":   map[string]any{"type": "integer"},
				"count":      map[string]any{"type": "integer"},
			},
			"required": []string{"path"},
		},
	}
}

func (FileReadTool) Call(_ context.Context, inv Invocation) (Result, error) {
	args := fileReadArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.Path == "" {
		args.Path = firstNonEmpty(args.Filename, args.File)
	}
	if args.LineStart == 0 {
		args.LineStart = args.StartLine
	}
	if args.LineEnd == 0 {
		args.LineEnd = args.EndLine
	}
	if args.Count == 0 {
		args.Count = maxInt(args.Lines, args.NumLines)
	}
	if args.LineStart == 0 {
		args.LineStart = intValue(inv.RawArgs["line"])
	}
	if args.Path == "" {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileReadTool", "path가 비어 있습니다", nil)
	}
	if args.MaxBytes <= 0 || args.MaxBytes > inv.Config.ToolMaxOutputBytes {
		args.MaxBytes = min(inv.Config.ToolMaxOutputBytes, 4000)
	}

	resolved, err := resolvePath(inv.WorkDir, args.Path)
	if err != nil {
		return Result{}, err
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileReadTool", "파일 상태를 읽지 못했습니다", err)
	}

	if info.IsDir() {
		entries, err := os.ReadDir(resolved)
		if err != nil {
			return Result{}, apperrors.New(apperrors.KindTool, "tools.FileReadTool", "디렉터리 목록을 읽지 못했습니다", err)
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if entry.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		sort.Strings(names)
		return Result{
			Content: strings.Join(names, "\n"),
			Meta: map[string]any{
				"path": resolved,
				"type": "directory",
			},
		}, nil
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileReadTool", "파일을 읽지 못했습니다", err)
	}
	if args.Count > 0 && args.LineEnd == 0 {
		if args.LineStart <= 0 {
			args.LineStart = 1
		}
		args.LineEnd = args.LineStart + args.Count - 1
	}
	if args.LineStart > 0 || args.LineEnd > 0 {
		lines := strings.Split(string(data), "\n")
		start := args.LineStart
		end := args.LineEnd
		if start <= 0 {
			start = 1
		}
		if end <= 0 || end > len(lines) {
			end = len(lines)
		}
		if start > end || start > len(lines) {
			return Result{}, apperrors.New(apperrors.KindTool, "tools.FileReadTool", "유효하지 않은 줄 범위입니다", nil)
		}
		content := strings.Join(lines[start-1:end], "\n")
		if len(content) > args.MaxBytes {
			content = content[:args.MaxBytes]
		}
		return Result{
			Content: content,
			Meta: map[string]any{
				"path":       resolved,
				"type":       "file",
				"line_start": start,
				"line_end":   end,
			},
		}, nil
	}
	if len(data) > args.MaxBytes {
		data = data[:args.MaxBytes]
	}

	return Result{
		Content: string(data),
		Meta: map[string]any{
			"path":  resolved,
			"type":  "file",
			"bytes": len(data),
		},
	}, nil
}

type FileWriteTool struct{}

type fileWriteArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (FileWriteTool) Spec() Spec {
	return Spec{
		Name:        "file_write",
		Description: "작업 디렉터리 내부에 파일을 생성하거나 덮어씁니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string"},
				"content": map[string]any{"type": "string"},
			},
			"required": []string{"path", "content"},
		},
	}
}

func (FileWriteTool) Call(_ context.Context, inv Invocation) (Result, error) {
	args := fileWriteArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.Path == "" {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileWriteTool", "path가 비어 있습니다", nil)
	}

	resolved, err := resolvePath(inv.WorkDir, args.Path)
	if err != nil {
		return Result{}, err
	}

	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileWriteTool", "디렉터리를 생성하지 못했습니다", err)
	}

	if err := os.WriteFile(resolved, []byte(args.Content), 0o644); err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileWriteTool", "파일을 저장하지 못했습니다", err)
	}

	return Result{
		Content: "파일이 성공적으로 저장되었습니다.",
		Meta: map[string]any{
			"path":  resolved,
			"bytes": len(args.Content),
		},
	}, nil
}

type GrepSearchTool struct{}

type grepSearchArgs struct {
	Pattern         string `json:"pattern"`
	Query           string `json:"query"`
	Text            string `json:"text"`
	Glob            string `json:"glob"`
	MaxMatches      int    `json:"max_matches"`
	Limit           int    `json:"limit"`
	CaseInsensitive bool   `json:"case_insensitive"`
}

func (GrepSearchTool) Spec() Spec {
	return Spec{
		Name:        "grep_search",
		Description: "작업 디렉터리 내부에서 ripgrep으로 텍스트를 검색합니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern":          map[string]any{"type": "string"},
				"glob":             map[string]any{"type": "string"},
				"max_matches":      map[string]any{"type": "integer", "default": 20},
				"case_insensitive": map[string]any{"type": "boolean", "default": false},
			},
			"required": []string{"pattern"},
		},
	}
}

func (GrepSearchTool) Call(ctx context.Context, inv Invocation) (Result, error) {
	args := grepSearchArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.Pattern == "" {
		args.Pattern = firstNonEmpty(args.Query, args.Text)
	}
	if args.MaxMatches == 0 {
		args.MaxMatches = args.Limit
	}
	if strings.TrimSpace(args.Pattern) == "" {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.GrepSearchTool", "pattern이 비어 있습니다", nil)
	}
	if args.MaxMatches <= 0 || args.MaxMatches > 50 {
		args.MaxMatches = 20
	}

	cmdArgs := []string{"--line-number", "--color", "never", "--max-count", fmt.Sprintf("%d", args.MaxMatches)}
	if args.CaseInsensitive {
		cmdArgs = append(cmdArgs, "-i")
	}
	if args.Glob != "" {
		cmdArgs = append(cmdArgs, "--glob", args.Glob)
	}
	cmdArgs = append(cmdArgs, args.Pattern, inv.WorkDir)

	cmd := exec.CommandContext(ctx, "rg", cmdArgs...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return Result{Content: "", Meta: map[string]any{"matches": 0}}, nil
		}
		return Result{}, apperrors.New(apperrors.KindTool, "tools.GrepSearchTool", "ripgrep 실행에 실패했습니다", err)
	}

	if len(output) > inv.Config.ToolMaxOutputBytes {
		output = output[:inv.Config.ToolMaxOutputBytes]
	}
	return Result{
		Content: string(output),
		Meta: map[string]any{
			"pattern": args.Pattern,
		},
	}, nil
}

type ShellRunTool struct{}

type shellRunArgs struct {
	Command        string `json:"command"`
	Cmd            string `json:"cmd"`
	Script         string `json:"script"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Timeout        int    `json:"timeout"`
}

func (ShellRunTool) Spec() Spec {
	return Spec{
		Name:        "shell_run",
		Description: "작업 디렉터리에서 셸 명령을 실행합니다. 파괴적 명령은 차단됩니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command":         map[string]any{"type": "string"},
				"timeout_seconds": map[string]any{"type": "integer", "default": 20},
			},
			"required": []string{"command"},
		},
	}
}

func (ShellRunTool) Call(ctx context.Context, inv Invocation) (Result, error) {
	if !inv.Config.ShellEnabled {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.ShellRunTool", "shell 실행이 비활성화되어 있습니다", nil)
	}
	if err := enforcePolicy("shell", inv.Config.ShellPolicy); err != nil {
		return Result{}, err
	}

	args := shellRunArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.Command == "" {
		args.Command = firstNonEmpty(args.Cmd, args.Script)
	}
	command := strings.TrimSpace(args.Command)
	if command == "" {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.ShellRunTool", "command가 비어 있습니다", nil)
	}
	if err := validateShellCommand(command); err != nil {
		return Result{}, err
	}

	timeout := 20 * time.Second
	if args.TimeoutSeconds == 0 {
		args.TimeoutSeconds = args.Timeout
	}
	if args.TimeoutSeconds > 0 && args.TimeoutSeconds < 300 {
		timeout = time.Duration(args.TimeoutSeconds) * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "bash", "-lc", command)
	cmd.Dir = inv.WorkDir
	output, err := cmd.CombinedOutput()
	if len(output) > inv.Config.ToolMaxOutputBytes {
		output = output[:inv.Config.ToolMaxOutputBytes]
	}
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.ShellRunTool", "셸 명령 실행에 실패했습니다: "+strings.TrimSpace(string(output)), err)
	}

	return Result{
		Content: string(output),
		Meta: map[string]any{
			"command": command,
		},
	}, nil
}

func validateShellCommand(command string) error {
	dangerous := []string{
		"rm -rf /", "shutdown", "reboot", "mkfs", "dd if=", ">:",
		"sudo ", "chmod -R 777 /", "kill -9 -1", ":(){", " git reset --hard",
	}
	lower := strings.ToLower(command)
	for _, token := range dangerous {
		if strings.Contains(lower, token) {
			return apperrors.New(apperrors.KindTool, "tools.validateShellCommand", "위험한 셸 명령은 허용되지 않습니다", nil)
		}
	}
	return nil
}

type HTTPFetchTool struct{}

type httpFetchArgs struct {
	URL      string `json:"url"`
	URI      string `json:"uri"`
	Link     string `json:"link"`
	MaxBytes int    `json:"max_bytes"`
	Limit    int    `json:"limit"`
}

func (HTTPFetchTool) Spec() Spec {
	return Spec{
		Name:        "http_fetch",
		Description: "HTTP/HTTPS URL을 가져옵니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url":       map[string]any{"type": "string"},
				"max_bytes": map[string]any{"type": "integer", "default": 4000},
			},
			"required": []string{"url"},
		},
	}
}

func (HTTPFetchTool) Call(ctx context.Context, inv Invocation) (Result, error) {
	if err := enforcePolicy("http", inv.Config.HTTPPolicy); err != nil {
		return Result{}, err
	}
	args := httpFetchArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.URL == "" {
		args.URL = firstNonEmpty(args.URI, args.Link)
	}
	if args.MaxBytes == 0 {
		args.MaxBytes = args.Limit
	}
	if !strings.HasPrefix(args.URL, "http://") && !strings.HasPrefix(args.URL, "https://") {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.HTTPFetchTool", "http/https URL만 허용됩니다", nil)
	}
	if args.MaxBytes <= 0 || args.MaxBytes > inv.Config.ToolMaxOutputBytes {
		args.MaxBytes = inv.Config.ToolMaxOutputBytes
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, args.URL, nil)
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.HTTPFetchTool", "HTTP 요청을 생성하지 못했습니다", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.HTTPFetchTool", "HTTP 요청에 실패했습니다", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(args.MaxBytes)))
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.HTTPFetchTool", "응답을 읽지 못했습니다", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.HTTPFetchTool", "HTTP 오류: "+resp.Status, nil)
	}

	return Result{
		Content: string(body),
		Meta: map[string]any{
			"url":         args.URL,
			"status_code": resp.StatusCode,
		},
	}, nil
}

func resolvePath(workDir, target string) (string, error) {
	path := target
	if !filepath.IsAbs(path) {
		path = filepath.Join(workDir, path)
	}
	path = filepath.Clean(path)

	rel, err := filepath.Rel(workDir, path)
	if err != nil {
		return "", apperrors.New(apperrors.KindTool, "tools.resolvePath", "경로를 정규화하지 못했습니다", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", apperrors.New(apperrors.KindTool, "tools.resolvePath", "작업 디렉터리 밖의 경로는 읽을 수 없습니다", nil)
	}
	return path, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(values ...int) int {
	best := 0
	for _, value := range values {
		if value > best {
			best = value
		}
	}
	return best
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func intValue(v any) int {
	switch value := v.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(value))
		return n
	default:
		return 0
	}
}

func enforcePolicy(name, policy string) error {
	switch config.NormalizePolicy(policy) {
	case "allow":
		return nil
	case "confirm":
		return apperrors.New(apperrors.KindTool, "tools.enforcePolicy", name+" 도구는 현재 승인 필요 모드입니다", nil)
	default:
		return apperrors.New(apperrors.KindTool, "tools.enforcePolicy", name+" 도구는 현재 차단되어 있습니다", nil)
	}
}
