package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
	"ollama_client/internal/memory"
	"ollama_client/internal/ollama"
	"ollama_client/internal/prompt"
	"ollama_client/internal/rag"
	"ollama_client/internal/summarizer"
	"ollama_client/internal/tools"
)

type Agent struct {
	Client   *ollama.Client
	Registry *tools.Registry
	Memory   *memory.Manager
	RAG      rag.Index
	Config   config.Config
	Logger   *slog.Logger
	WorkDir  string
	TraceID  string
	Prompts  prompt.Set
}

type action struct {
	Type      string         `json:"type"`
	Message   string         `json:"message,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
	Reason    string         `json:"reason,omitempty"`
}

type Trace struct {
	Step       int            `json:"step"`
	Kind       string         `json:"kind"`
	Tool       string         `json:"tool,omitempty"`
	Arguments  map[string]any `json:"arguments,omitempty"`
	Content    string         `json:"content,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	DurationMS int64          `json:"duration_ms,omitempty"`
}

type UsageMetrics struct {
	PromptTokens int   `json:"prompt_tokens"`
	EvalTokens   int   `json:"eval_tokens"`
	TotalTokens  int   `json:"total_tokens"`
	DurationMS   int64 `json:"duration_ms"`
}

type RunResult struct {
	Message string       `json:"message"`
	Traces  []Trace      `json:"traces"`
	Usage   UsageMetrics `json:"usage"`
}

type RunHooks struct {
	OnStatus        func(string)
	OnFinalChunk    func(string) error
	OnThinkingChunk func(string) error
	OnToolApproval  func(tool string, args map[string]any) (bool, error)
	OnUsage         func(UsageMetrics)
}

func (a *Agent) Run(ctx context.Context, userPrompt string) (string, error) {
	result, err := a.RunDetailed(ctx, userPrompt)
	if err != nil {
		return "", err
	}
	return result.Message, nil
}

func (a *Agent) RunDetailed(ctx context.Context, userPrompt string) (RunResult, error) {
	return a.RunDetailedWithHooks(ctx, userPrompt, RunHooks{})
}

func (a *Agent) RunDetailedWithHooks(ctx context.Context, userPrompt string, hooks RunHooks) (RunResult, error) {
	if strings.TrimSpace(a.Config.Model) == "" {
		return RunResult{}, apperrors.New(apperrors.KindConfig, "orchestrator.Run", "모델 이름이 비어 있습니다", nil)
	}

	a.Memory.Add("user", "", userPrompt)
	a.notifyStatus(hooks, "RAG 근거 검색 중")
	evidence := a.RAG.Search(userPrompt, 3)
	traces := make([]Trace, 0, a.Config.MaxSteps*2)
	var usage UsageMetrics
	startTime := time.Now()

	if route, ok := preRoute(userPrompt, a.WorkDir); ok {
		result, err := a.executeTool(ctx, 0, route, hooks)
		if err == nil {
			evidence = nil
			traces = append(traces, result...)
		}
	}

	for step := 1; step <= a.Config.MaxSteps; step++ {
		prompt := a.Memory.BuildPrompt(userPrompt, a.Registry.Specs(), evidence, a.Prompts)
		a.Logger.Debug("orchestrator step", "step", step, "prompt_chars", len(prompt), "evidence", len(evidence))
		a.notifyStatus(hooks, fmt.Sprintf("모델 계획 생성 중 (%d/%d)", step, a.Config.MaxSteps))

		resp, err := a.callModel(ctx, prompt)
		if err != nil {
			return RunResult{Traces: traces, Usage: usage}, err
		}
		usage.PromptTokens += resp.PromptEvalCount
		usage.EvalTokens += resp.EvalCount
		usage.TotalTokens = usage.PromptTokens + usage.EvalTokens

		raw := strings.TrimSpace(resp.Message.Content)
		a.Logger.Debug("orchestrator raw response", "step", step, "raw", raw)
		modelTrace := Trace{Step: step, Kind: "model", Content: raw}

		act, err := parseAction(raw)
		if err != nil {
			modelTrace.Reason = "JSON 파싱 실패"
			traces = append(traces, modelTrace)
			a.Logger.Debug("orchestrator parse fallback", "step", step, "error", err)
			a.Memory.Add("assistant", "", "model parse error: "+raw)
			if step == a.Config.MaxSteps {
				return RunResult{Message: raw, Traces: traces}, nil
			}
			continue
		}
		modelTrace.Tool = act.Tool
		switch act.Type {
		case "tool":
			modelTrace.Reason = act.Reason
		case "final":
			modelTrace.Reason = "최종 응답 결정"
		default:
			modelTrace.Reason = act.Type
		}
		traces = append(traces, modelTrace)
		if act.Type == "final" {
			message := strings.TrimSpace(act.Message)
			if message == "" {
				message = raw
			}
			if hooks.OnFinalChunk != nil {
				a.notifyStatus(hooks, "최종 응답 생성 중")
				streamed, finalUsage, err := a.streamFinalAnswerWithUsage(ctx, userPrompt, message, hooks.OnFinalChunk, hooks.OnThinkingChunk)
				if err != nil {
					return RunResult{Traces: traces, Usage: usage}, err
				}
				usage.PromptTokens += finalUsage.PromptTokens
				usage.EvalTokens += finalUsage.EvalTokens
				usage.TotalTokens = usage.PromptTokens + usage.EvalTokens
				message = streamed
				traces = append(traces, Trace{
					Step:    step,
					Kind:    "final",
					Content: message,
					Reason:  "스트리밍 최종 응답",
				})
			}
			a.Memory.Add("assistant", "", message)
			usage.DurationMS = time.Since(startTime).Milliseconds()
			if hooks.OnUsage != nil {
				hooks.OnUsage(usage)
			}
			return RunResult{Message: message, Traces: traces, Usage: usage}, nil
		}
		if act.Type != "tool" {
			return RunResult{Message: raw, Traces: traces}, nil
		}
		if strings.TrimSpace(act.Tool) == "" {
			return RunResult{}, apperrors.New(apperrors.KindModel, "orchestrator.Run", "모델이 빈 도구명을 반환했습니다", nil)
		}

		act = enrichAction(act, userPrompt)
		stepTraces, err := a.executeTool(ctx, step, act, hooks)
		traces = append(traces, stepTraces...)
		if err != nil {
			continue
		}
		evidence = nil
	}

	return RunResult{}, apperrors.New(apperrors.KindModel, "orchestrator.Run", "최대 단계 수를 초과했습니다", nil)
}

func (a *Agent) callModel(ctx context.Context, prompt string) (ollama.ChatResponse, error) {
	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		stepCtx, cancel := context.WithTimeout(ctx, a.Config.Timeout())
		resp, err := a.Client.Chat(stepCtx, ollama.ChatRequest{
			Model: a.Config.Model,
			Messages: []ollama.Message{
				{Role: "system", Content: a.Prompts.OrchestratorSystem},
				{Role: "user", Content: prompt},
			},
			Stream: false,
		})
		cancel()
		if err == nil {
			return resp, nil
		}
		lastErr = err
		a.Logger.Debug("orchestrator model retry", "attempt", attempt, "error", err)
		time.Sleep(250 * time.Millisecond)
	}
	return ollama.ChatResponse{}, lastErr
}
func (a *Agent) executeTool(ctx context.Context, step int, act action, hooks RunHooks) ([]Trace, error) {
	act.Tool = a.normalizeRequestedTool(act.Tool)

	// 보안 정책 검사: 도구 허용 목록 (Allowlist)
	if len(a.Config.AllowedTools) > 0 {
		allowed := false
		for _, t := range a.Config.AllowedTools {
			if strings.EqualFold(t, act.Tool) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, apperrors.New(apperrors.KindTool, "orchestrator.executeTool", "허용된 도구 목록에 없는 도구입니다: "+act.Tool, nil)
		}
	}

	// 보안 정책 검사: 셸 명령 패턴 차단
	if act.Tool == "shell_run" || act.Tool == "shell_exec" {
		if cmd, ok := act.Arguments["command"].(string); ok {
			for _, pattern := range a.Config.BlockedShellPatterns {
				if strings.Contains(cmd, pattern) {
					return nil, apperrors.New(apperrors.KindTool, "orchestrator.executeTool", "차단된 셸 명령 패턴이 포함되어 있습니다: "+pattern, nil)
				}
			}
		}
	}

	// 보안 정책 검사: 작업 디렉터리 샌드박싱 (파일 관련 도구)
	if a.Config.WorkDirSandbox && (strings.Contains(act.Tool, "file") || strings.Contains(act.Tool, "read") || strings.Contains(act.Tool, "write")) {
		if path, ok := act.Arguments["path"].(string); ok {
			if !filepath.IsAbs(path) {
				path = filepath.Join(a.WorkDir, path)
			}
			path = filepath.Clean(path)
			rel, err := filepath.Rel(a.WorkDir, path)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, apperrors.New(apperrors.KindTool, "orchestrator.executeTool", "작업 디렉터리 밖 경로 접근이 차단되었습니다: "+path, nil)
			}
		}
	}

	// 보안 정책 검사: HTTP 도메인 제한
	if act.Tool == "http_fetch" && len(a.Config.AllowedHTTPDomains) > 0 {
		if u, ok := act.Arguments["url"].(string); ok {
			allowed := false
			for _, domain := range a.Config.AllowedHTTPDomains {
				if strings.Contains(u, domain) {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, apperrors.New(apperrors.KindTool, "orchestrator.executeTool", "허용된 HTTP 도메인 목록에 없는 URL입니다: "+u, nil)
			}
		}
	}

	if hooks.OnToolApproval != nil {
		a.notifyStatus(hooks, "사용자 승인 대기 중: "+act.Tool)
		approved, err := hooks.OnToolApproval(act.Tool, act.Arguments)
		if err != nil {
			return nil, err
		}
		if !approved {
			trace := Trace{
				Step:      step,
				Kind:      "tool",
				Tool:      act.Tool,
				Arguments: act.Arguments,
				Reason:    act.Reason,
				Content:   "사용자에 의해 도구 실행이 거부되었습니다.",
			}
			a.Memory.Add("tool", act.Tool, trace.Content)
			return []Trace{trace}, apperrors.New(apperrors.KindTool, "orchestrator.executeTool", "도구 실행이 사용자에 의해 거부되었습니다", nil)
		}
	}

	a.notifyStatus(hooks, "도구 실행 중: "+act.Tool)
	a.Memory.Add("assistant", "", fmt.Sprintf("tool request: %s %v", act.Tool, act.Arguments))
	start := time.Now()
	toolCtx, toolCancel := context.WithTimeout(ctx, a.Config.Timeout())
	result, err := a.Registry.Run(toolCtx, act.Tool, tools.Invocation{
		RawArgs:  act.Arguments,
		Config:   a.Config,
		WorkDir:  a.WorkDir,
		Logger:   a.Logger,
		TraceID:  a.TraceID,
		ToolName: act.Tool,
	})
	toolCancel()
	duration := time.Since(start).Milliseconds()
	trace := Trace{
		Step:       step,
		Kind:       "tool",
		Tool:       act.Tool,
		Arguments:  act.Arguments,
		Reason:     act.Reason,
		DurationMS: duration,
	}
	if err != nil {
		errText := "tool error: " + err.Error()
		trace.Content = errText
		a.Memory.Add("tool", act.Tool, errText)
		return []Trace{trace}, err
	}
	summary := summarizer.Summarize(act.Tool, result)
	trace.Content = summary
	a.Memory.Add("tool", act.Tool, summary)
	return []Trace{trace}, nil
}

func (a *Agent) streamFinalAnswerWithUsage(ctx context.Context, userPrompt, draft string, onChunk func(string) error, onThinking func(string) error) (string, UsageMetrics, error) {
	stepCtx, cancel := context.WithTimeout(ctx, a.Config.Timeout())
	defer cancel()

	finalPrompt := a.Memory.BuildAnswerPrompt(userPrompt, draft)
	var b strings.Builder
	var usage UsageMetrics
	err := a.Client.ChatStream(stepCtx, ollama.ChatRequest{
		Model: a.Config.Model,
		Messages: []ollama.Message{
			{Role: "system", Content: a.Prompts.ChatSystem},
			{Role: "user", Content: finalPrompt},
		},
		Stream: true,
		Think:  a.Config.Think,
	}, func(chunk ollama.ChatStreamResponse) error {
		if chunk.Message.Thinking != "" && onThinking != nil {
			return onThinking(chunk.Message.Thinking)
		}
		if chunk.Message.Content != "" {
			b.WriteString(chunk.Message.Content)
			if err := onChunk(chunk.Message.Content); err != nil {
				return err
			}
		}
		if chunk.Done {
			usage.PromptTokens = chunk.PromptEvalCount
			usage.EvalTokens = chunk.EvalCount
			usage.TotalTokens = usage.PromptTokens + usage.EvalTokens
		}
		return nil
	})
	if err != nil {
		return "", usage, err
	}
	message := strings.TrimSpace(b.String())
	if message == "" {
		message = strings.TrimSpace(draft)
	}
	if message == "" {
		return "", usage, apperrors.New(apperrors.KindModel, "orchestrator.streamFinalAnswer", "최종 응답이 비어 있습니다", nil)
	}
	return message, usage, nil
}

func (a *Agent) notifyStatus(hooks RunHooks, status string) {
	if hooks.OnStatus != nil {
		hooks.OnStatus(status)
	}
}

func parseAction(raw string) (action, error) {
	act := action{}
	if err := json.Unmarshal([]byte(raw), &act); err == nil {
		return act, nil
	}

	block, ok := extractFirstJSONObject(raw)
	if !ok {
		return action{}, apperrors.New(apperrors.KindModel, "orchestrator.parseAction", "JSON 블록을 찾지 못했습니다", nil)
	}
	if err := json.Unmarshal([]byte(block), &act); err != nil {
		return action{}, apperrors.New(apperrors.KindModel, "orchestrator.parseAction", "JSON 응답을 해석하지 못했습니다", err)
	}
	return act, nil
}

func extractFirstJSONObject(raw string) (string, bool) {
	start := strings.Index(raw, "{")
	if start < 0 {
		return "", false
	}

	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(raw); i++ {
		ch := raw[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inString {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return raw[start : i+1], true
			}
		}
	}
	return "", false
}

func preRoute(prompt, workDir string) (action, bool) {
	lower := strings.ToLower(prompt)
	if strings.Contains(lower, "readme.md") &&
		(strings.Contains(lower, "읽") || strings.Contains(lower, "요약") || strings.Contains(lower, "summary") || strings.Contains(lower, "summar") || strings.Contains(lower, "출력")) {
		if _, err := filepath.Abs(filepath.Join(workDir, "README.md")); err == nil {
			return action{
				Type: "tool",
				Tool: "file_read",
				Arguments: map[string]any{
					"path":      "README.md",
					"max_bytes": 4000,
				},
				Reason: "호스트 사전 라우팅: README 요청",
			}, true
		}
	}
	if strings.Contains(lower, "프로젝트 구조") || strings.Contains(lower, "project structure") ||
		(strings.Contains(lower, "구조") && strings.Contains(lower, "요약")) {
		return action{
			Type: "tool",
			Tool: "shell_run",
			Arguments: map[string]any{
				"command": "find . -maxdepth 2 -mindepth 1 | sed 's#^./##' | sort | head -200",
				"timeout": 10,
			},
			Reason: "호스트 사전 라우팅: 프로젝트 구조 요청",
		}, true
	}
	return action{}, false
}

func enrichAction(act action, userPrompt string) action {
	tool := strings.ToLower(strings.TrimSpace(act.Tool))
	if tool != "file_read" && tool != "fileread" && tool != "read_file" {
		return act
	}
	if act.Arguments == nil {
		act.Arguments = map[string]any{}
	}
	if _, ok := act.Arguments["path"]; ok {
		return act
	}
	lower := strings.ToLower(userPrompt)
	if strings.Contains(lower, "readme.md") {
		act.Arguments["path"] = "README.md"
	}
	return act
}

func (a *Agent) normalizeRequestedTool(name string) string {
	// 1. 모델별 별칭(Alias) 먼저 확인
	if a.Config.ToolAliases != nil {
		if resolved, ok := a.Config.ToolAliases[name]; ok {
			return resolved
		}
	}

	if resolved, ok := a.Registry.ResolveName(name); ok {
		return resolved
	}
	return name
}
