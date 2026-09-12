package tools

import (
	"context"
	"encoding/json"
	"errors"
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
	"ollama_client/internal/media"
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
		FileEditTool{},
		FileFindTool{},
		GrepSearchTool{},
		ShellRunTool{},
		HTTPFetchTool{},
	}
}

type FileReadTool struct{}

type fileReadArgs struct {
	Path        string `json:"path"`
	Filename    string `json:"filename"`
	File        string `json:"file"`
	MaxBytes    int    `json:"max_bytes"`
	LineStart   int    `json:"line_start"`
	StartLine   int    `json:"start_line"`
	LineEnd     int    `json:"line_end"`
	EndLine     int    `json:"end_line"`
	Count       int    `json:"count"`
	Lines       int    `json:"lines"`
	NumLines    int    `json:"num_lines"`
	LineNumbers bool   `json:"line_numbers"`
}

func (FileReadTool) Spec() Spec {
	return Spec{
		Name:        "file_read",
		Description: "작업 디렉터리 내부 파일을 읽거나 디렉터리 목록을 조회합니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":         map[string]any{"type": "string"},
				"max_bytes":    map[string]any{"type": "integer", "default": 4000},
				"line_start":   map[string]any{"type": "integer"},
				"line_end":     map[string]any{"type": "integer"},
				"count":        map[string]any{"type": "integer"},
				"line_numbers": map[string]any{"type": "boolean", "description": "true이면 라인 번호를 붙여서 반환"},
			},
			"required": []string{"path"},
		},
	}
}

func (FileReadTool) Call(ctx context.Context, inv Invocation) (Result, error) {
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

	switch media.DetectFileKind(resolved) {
	case "pdf":
		text, err := media.ExtractPDFText(ctx, resolved)
		if err != nil {
			return Result{}, apperrors.New(apperrors.KindTool, "tools.FileReadTool", err.Error(), err)
		}
		if args.MaxBytes > 0 && len(text) > args.MaxBytes {
			text = text[:args.MaxBytes]
		}
		return Result{
			Content: text,
			Meta: map[string]any{
				"path": resolved,
				"type": "pdf",
			},
		}, nil
	case "image":
		return Result{
			Content: fmt.Sprintf("이미지 파일입니다. 이미지를 분석하려면 pipe 커맨드를 사용하세요: ollama-client pipe --file %q \"이미지를 설명해줘\"", resolved),
			Meta: map[string]any{
				"path": resolved,
				"type": "image",
				"size": info.Size(),
				"ext":  filepath.Ext(resolved),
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
		content := addLineNumbers(args.LineNumbers, lines[start-1:end], start)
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
	content := addLineNumbers(args.LineNumbers, strings.Split(string(data), "\n"), 1)
	return Result{
		Content: content,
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

type FileEditTool struct{}

type fileEditArgs struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"`
}

func (FileEditTool) Spec() Spec {
	return Spec{
		Name:        "file_edit",
		Description: "파일의 특정 텍스트를 교체합니다. 먼저 file_read로 정확한 텍스트를 확인하세요",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":        map[string]any{"type": "string"},
				"old_string":  map[string]any{"type": "string", "description": "교체할 기존 텍스트 (정확히 일치해야 함)"},
				"new_string":  map[string]any{"type": "string", "description": "교체할 새 텍스트"},
				"replace_all": map[string]any{"type": "boolean", "description": "true면 모든 일치 교체, false면 첫 번째만 (기본 false)"},
			},
			"required": []string{"path", "old_string", "new_string"},
		},
	}
}

func (FileEditTool) Call(_ context.Context, inv Invocation) (Result, error) {
	args := fileEditArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.Path == "" {
		return Result{}, apperrors.New(apperrors.KindModel, "tools.FileEditTool", "path가 비어 있습니다", nil)
	}
	if args.OldString == "" {
		return Result{}, apperrors.New(apperrors.KindModel, "tools.FileEditTool", "old_string이 비어 있습니다", nil)
	}

	resolved, err := resolvePath(inv.WorkDir, args.Path)
	if err != nil {
		return Result{}, err
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileEditTool", "파일을 읽지 못했습니다", err)
	}

	content := string(data)
	count := strings.Count(content, args.OldString)
	if count == 0 {
		return Result{}, apperrors.New(apperrors.KindModel, "tools.FileEditTool",
			"해당 텍스트를 찾을 수 없습니다. file_read로 정확한 내용을 먼저 확인하세요", nil)
	}
	if count > 1 && !args.ReplaceAll {
		return Result{}, apperrors.New(apperrors.KindModel, "tools.FileEditTool",
			fmt.Sprintf("%d개의 일치가 있습니다. replace_all:true 또는 더 구체적인 텍스트를 사용하세요", count), nil)
	}

	var updated string
	if args.ReplaceAll {
		updated = strings.ReplaceAll(content, args.OldString, args.NewString)
	} else {
		updated = strings.Replace(content, args.OldString, args.NewString, 1)
	}

	if err := os.WriteFile(resolved, []byte(updated), 0o644); err != nil {
		return Result{}, apperrors.New(apperrors.KindTool, "tools.FileEditTool", "파일을 저장하지 못했습니다", err)
	}

	replaced := count
	if !args.ReplaceAll {
		replaced = 1
	}
	return Result{
		Content: fmt.Sprintf("파일 수정 완료 (%d곳 교체)", replaced),
		Meta: map[string]any{
			"path":     resolved,
			"replaced": replaced,
		},
	}, nil
}

type FileFindTool struct{}

type fileFindArgs struct {
	Pattern    string `json:"pattern"`
	Dir        string `json:"dir"`
	MaxDepth   int    `json:"max_depth"`
	MaxResults int    `json:"max_results"`
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, ".cache": true,
	"vendor": true, "dist": true, "build": true, ".idea": true, ".vscode": true,
}

func (FileFindTool) Spec() Spec {
	return Spec{
		Name:        "file_find",
		Description: "파일명 패턴으로 파일을 검색합니다",
		Source:      "local",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern":     map[string]any{"type": "string", "description": "파일명 glob 패턴 (예: *.go, main.*)"},
				"dir":         map[string]any{"type": "string", "description": "검색 시작 디렉터리 (기본 '.')"},
				"max_depth":   map[string]any{"type": "integer", "description": "최대 탐색 깊이 (기본 4)"},
				"max_results": map[string]any{"type": "integer", "description": "최대 결과 수 (기본 30)"},
			},
			"required": []string{"pattern"},
		},
	}
}

func (FileFindTool) Call(_ context.Context, inv Invocation) (Result, error) {
	args := fileFindArgs{}
	if err := DecodeArgs(inv.RawArgs, &args); err != nil {
		return Result{}, err
	}
	if args.Pattern == "" {
		return Result{}, apperrors.New(apperrors.KindModel, "tools.FileFindTool", "pattern이 비어 있습니다", nil)
	}
	if args.Dir == "" {
		args.Dir = "."
	}
	if args.MaxDepth <= 0 {
		args.MaxDepth = 4
	}
	if args.MaxResults <= 0 {
		args.MaxResults = 30
	}

	startDir, err := resolvePath(inv.WorkDir, args.Dir)
	if err != nil {
		return Result{}, err
	}

	baseDepth := strings.Count(filepath.ToSlash(startDir), "/")
	var matches []string

	_ = filepath.WalkDir(startDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // 읽을 수 없는 항목은 건너뛴다
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			depth := strings.Count(filepath.ToSlash(path), "/") - baseDepth
			if depth >= args.MaxDepth {
				return filepath.SkipDir
			}
			return nil
		}
		ok, _ := filepath.Match(args.Pattern, d.Name())
		if ok {
			rel, relErr := filepath.Rel(inv.WorkDir, path)
			if relErr != nil {
				rel = path
			}
			matches = append(matches, rel)
			if len(matches) >= args.MaxResults {
				return filepath.SkipAll
			}
		}
		return nil
	})

	if len(matches) == 0 {
		return Result{Content: "일치하는 파일이 없습니다.", Meta: map[string]any{"pattern": args.Pattern}}, nil
	}
	return Result{
		Content: strings.Join(matches, "\n"),
		Meta:    map[string]any{"pattern": args.Pattern, "count": len(matches)},
	}, nil
}

func addLineNumbers(enabled bool, lines []string, startLine int) string {
	if !enabled {
		return strings.Join(lines, "\n")
	}
	var b strings.Builder
	for i, line := range lines {
		fmt.Fprintf(&b, "%d\t%s\n", startLine+i, line)
	}
	return strings.TrimRight(b.String(), "\n")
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
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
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
