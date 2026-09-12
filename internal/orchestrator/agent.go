package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"regexp"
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

// ModelClient는 에이전트 루프가 사용하는 모델 인터페이스다. 테스트에서 페이크로 교체한다.
type ModelClient interface {
	Chat(ctx context.Context, req ollama.ChatRequest) (ollama.ChatResponse, error)
	ChatStream(ctx context.Context, req ollama.ChatRequest, onChunk func(ollama.ChatStreamResponse) error) error
	GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error)
}

type Agent struct {
	Client    ModelClient
	Registry  *tools.Registry
	Memory    *memory.Manager
	RAG       rag.Index
	Config    config.Config
	Logger    *slog.Logger
	WorkDir   string
	TraceID   string
	Prompts   prompt.Set
	Format    any
	toolCache map[string]tools.Result
	// retryDelay는 모델 호출 재시도 사이 대기 시간. 테스트에서 0으로 주입한다.
	retryDelay time.Duration
}

// maxModelAttempts는 한 스텝에서 모델 호출을 시도하는 최대 횟수다.
const maxModelAttempts = 2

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
	Message   string       `json:"message"`
	Traces    []Trace      `json:"traces"`
	Usage     UsageMetrics `json:"usage"`
	Truncated bool         `json:"truncated,omitempty"` // done_reason=="length" 응답 잘림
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
	var evidence []rag.Match
	if !a.Config.DisableRAG {
		a.notifyStatus(hooks, "RAG 근거 검색 중")
		evidence = a.RAG.Search(ctx, a.Client, a.Config.RAGEmbeddingModel, userPrompt, 3)
	}
	traces := make([]Trace, 0, a.Config.MaxSteps*2)
	var usage UsageMetrics
	startTime := time.Now()

	if isToolListQuery(userPrompt) {
		msg := buildToolListMessage(a.Registry.Specs())
		a.Memory.Add("assistant", "", msg)
		usage.DurationMS = time.Since(startTime).Milliseconds()
		if hooks.OnUsage != nil {
			hooks.OnUsage(usage)
		}
		return RunResult{Message: msg, Traces: traces, Usage: usage}, nil
	}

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

		if resp.DoneReason == "length" {
			a.Logger.Debug("orchestrator response truncated by context limit", "step", step)
			a.Memory.Add("system", "", "응답이 잘렸습니다. JSON을 더 짧게 작성하세요: {\"type\":\"tool\",\"tool\":\"이름\",\"arguments\":{}} 또는 {\"type\":\"final\",\"message\":\"한 문장 답변\"}")
		}

		raw := strings.TrimSpace(resp.Message.Content)
		a.Logger.Debug("orchestrator raw response", "step", step, "raw", raw)
		modelTrace := Trace{Step: step, Kind: "model", Content: raw}

		act, err := parseAction(raw)
		if err != nil {
			modelTrace.Reason = "JSON 파싱 실패"
			traces = append(traces, modelTrace)
			a.Logger.Debug("orchestrator parse fallback", "step", step, "error", err)
			if raw != "" {
				a.Memory.Add("assistant", "", raw)
			}
			a.Memory.Add("system", "", "JSON만 출력: {\"type\":\"final\",\"message\":\"답변\"} 또는 {\"type\":\"tool\",\"tool\":\"이름\",\"arguments\":{}}")
			// step 소모 없이 즉시 재시도
			if retryResp, retryErr := a.callModel(ctx, a.Memory.BuildPrompt(userPrompt, a.Registry.Specs(), evidence, a.Prompts)); retryErr == nil {
				retryRaw := strings.TrimSpace(retryResp.Message.Content)
				if retried, retryParseErr := parseAction(retryRaw); retryParseErr == nil {
					act, err = retried, nil
					raw = retryRaw
					modelTrace.Content = raw
				}
			}
			if err != nil {
				if step == a.Config.MaxSteps {
					return RunResult{Message: raw, Traces: traces}, nil
				}
				continue
			}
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
			toolDoneCount := 0
			for _, t := range traces {
				if t.Kind == "tool" {
					toolDoneCount++
				}
			}
			if toolDoneCount < 2 && isFakeIntentMessage(message) && step < a.Config.MaxSteps {
				a.Memory.Add("system", "", "도구를 사용하려면 tool 형식으로 응답하세요: {\"type\":\"tool\",\"tool\":\"도구명\",\"arguments\":{...}}")
				continue
			}
			if message == "" {
				message = raw
			}
			var truncated bool
			if hooks.OnFinalChunk != nil {
				a.notifyStatus(hooks, "최종 응답 생성 중")
				streamed, finalUsage, isTruncated, err := a.streamFinalAnswerWithUsage(ctx, userPrompt, message, hooks.OnFinalChunk, hooks.OnThinkingChunk)
				if err != nil {
					return RunResult{Traces: traces, Usage: usage}, err
				}
				usage.PromptTokens += finalUsage.PromptTokens
				usage.EvalTokens += finalUsage.EvalTokens
				usage.TotalTokens = usage.PromptTokens + usage.EvalTokens
				message = streamed
				truncated = isTruncated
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
			return RunResult{Message: message, Traces: traces, Usage: usage, Truncated: truncated}, nil
		}
		if act.Type != "tool" {
			return RunResult{Message: raw, Traces: traces}, nil
		}
		if strings.TrimSpace(act.Tool) == "" {
			return RunResult{}, apperrors.New(apperrors.KindModel, "orchestrator.Run", "모델이 빈 도구명을 반환했습니다", nil)
		}

		// 동일 도구 반복 실패 차단
		sameToolErrors := 0
		for _, t := range traces {
			if t.Kind == "tool" && t.Tool == act.Tool &&
				strings.HasPrefix(t.Content, "tool error") {
				sameToolErrors++
			}
		}
		if sameToolErrors >= 2 {
			a.Memory.Add("system", "", fmt.Sprintf(
				"'%s' 도구가 %d번 실패했습니다. 이 도구 사용을 중단하고 지금까지의 결과로 final 응답을 작성하세요.",
				act.Tool, sameToolErrors))
			continue
		}

		act = enrichAction(act, userPrompt)
		stepTraces, err := a.executeTool(ctx, step, act, hooks)
		traces = append(traces, stepTraces...)
		if err != nil && apperrors.IsKind(err, apperrors.KindModel) {
			// 인자 오류 → 피드백이 메모리에 있으므로 즉시 재시도 (step 소모 없음)
			if retryResp, retryErr := a.callModel(ctx, a.Memory.BuildPrompt(userPrompt, a.Registry.Specs(), evidence, a.Prompts)); retryErr == nil {
				retryRaw := strings.TrimSpace(retryResp.Message.Content)
				if retried, parseErr := parseAction(retryRaw); parseErr == nil && retried.Type == "tool" {
					retried = enrichAction(retried, userPrompt)
					retryTraces, retryExecErr := a.executeTool(ctx, step, retried, hooks)
					traces = append(traces, retryTraces...)
					if retryExecErr == nil {
						err = nil
					}
				}
			}
		}
		if err != nil {
			continue
		}
		evidence = nil
	}

	return RunResult{}, apperrors.New(apperrors.KindModel, "orchestrator.Run", "최대 단계 수를 초과했습니다", nil)
}

var agentActionSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"type": map[string]any{
			"type": "string",
			"enum": []string{"tool", "final"},
		},
		"message": map[string]any{
			"type": "string",
		},
		"tool": map[string]any{
			"type": "string",
		},
		"arguments": map[string]any{
			"type": "object",
		},
		"reason": map[string]any{
			"type": "string",
		},
	},
	"required": []string{"type"},
}

func (a *Agent) callModel(ctx context.Context, prompt string) (ollama.ChatResponse, error) {
	var lastErr error
	thinkOff := false
	var format any
	if a.Config.JSONSchemaEnabled {
		format = agentActionSchema
	}
	for attempt := 1; attempt <= maxModelAttempts; attempt++ {
		stepCtx, cancel := context.WithTimeout(ctx, a.Config.Timeout())
		resp, err := a.Client.Chat(stepCtx, ollama.ChatRequest{
			Model: a.Config.Model,
			Messages: []ollama.Message{
				{Role: "system", Content: a.Prompts.OrchestratorSystem},
				{Role: "user", Content: prompt},
			},
			Stream:  false,
			Think:   &thinkOff,
			Format:  format,
			Options: a.Config.ModelOptions,
		})
		cancel()
		if err == nil {
			return resp, nil
		}
		lastErr = err
		a.Logger.Debug("orchestrator model retry", "attempt", attempt, "error", err)
		if attempt == maxModelAttempts {
			break // 마지막 시도 뒤에는 대기하지 않는다
		}
		if !sleepWithContext(ctx, a.retryDelay) {
			break // 컨텍스트가 취소됐으므로 더 시도하지 않는다
		}
	}
	return ollama.ChatResponse{}, lastErr
}

// sleepWithContext는 d만큼 대기하되 ctx가 먼저 취소되면 false를 반환한다.
func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// httpDomainAllowed는 URL의 호스트가 허용 목록에 있는지 검사한다.
// 허용 항목은 호스트 이름이며, 앞에 점을 붙이면 하위 도메인까지 허용한다
// (예: ".example.com"은 example.com과 api.example.com 모두 허용).
func httpDomainAllowed(rawURL string, allowed []string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return false
	}

	for _, entry := range allowed {
		domain := strings.ToLower(strings.TrimSpace(entry))
		if domain == "" {
			continue
		}

		if strings.HasPrefix(domain, ".") {
			base := strings.TrimPrefix(domain, ".")
			if host == base || strings.HasSuffix(host, "."+base) {
				return true
			}
			continue
		}

		if host == domain {
			return true
		}
	}

	return false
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
			if !httpDomainAllowed(u, a.Config.AllowedHTTPDomains) {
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

	if spec, ok := a.Registry.Spec(act.Tool); ok {
		if missing := validateRequiredArgs(spec, act.Arguments); len(missing) != 0 {
			fb := fmt.Sprintf("인자 누락 (%s): %s 필요. 올바른 형식: %s",
				act.Tool, strings.Join(missing, ", "), buildMissingHint(act.Tool, missing))
			a.Memory.Add("system", "", fb)
			trace := Trace{Step: step, Kind: "tool", Tool: act.Tool, Arguments: act.Arguments, Content: fb}
			return []Trace{trace}, apperrors.New(apperrors.KindModel, "orchestrator.executeTool", fb, nil)
		}
	}

	a.notifyStatus(hooks, "도구 실행 중: "+act.Tool)
	a.Memory.Add("assistant", "", fmt.Sprintf("tool request: %s %v", act.Tool, act.Arguments))
	start := time.Now()

	cacheKey := toolCacheKey(act.Tool, act.Arguments)
	if a.toolCache != nil {
		if cached, ok := a.toolCache[cacheKey]; ok {
			a.Logger.Debug("tool cache hit", "tool", act.Tool)
			summary := summarizer.Summarize(act.Tool, cached)
			trace := Trace{Step: step, Kind: "tool", Tool: act.Tool, Arguments: act.Arguments, Reason: act.Reason, DurationMS: 0, Content: summary}
			a.Memory.Add("tool", act.Tool, summary)
			return []Trace{trace}, nil
		}
	}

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
		feedback := errText
		if spec, ok := a.Registry.Spec(act.Tool); ok {
			feedback = errText + "\n올바른 인자 형식: " + buildSchemaHint(act.Tool, spec.InputSchema)
		}
		a.Memory.Add("tool", act.Tool, feedback)
		return []Trace{trace}, err
	}
	if a.toolCache == nil {
		a.toolCache = make(map[string]tools.Result)
	}
	a.toolCache[cacheKey] = result
	summary := summarizer.Summarize(act.Tool, result)
	trace.Content = summary
	a.Memory.Add("tool", act.Tool, summary)
	return []Trace{trace}, nil
}

func (a *Agent) streamFinalAnswerWithUsage(ctx context.Context, userPrompt, draft string, onChunk func(string) error, onThinking func(string) error) (string, UsageMetrics, bool, error) {
	stepCtx, cancel := context.WithTimeout(ctx, a.Config.Timeout())
	defer cancel()

	thinkOff := false
	think := a.Config.Think
	if think == nil {
		think = &thinkOff
	}

	finalPrompt := a.Memory.BuildAnswerPrompt(userPrompt, draft)
	var b strings.Builder
	var usage UsageMetrics
	var truncated bool
	err := a.Client.ChatStream(stepCtx, ollama.ChatRequest{
		Model: a.Config.Model,
		Messages: []ollama.Message{
			{Role: "system", Content: a.Prompts.ChatSystem},
			{Role: "user", Content: finalPrompt},
		},
		Stream: true,
		Think:  think,
		Format: a.Format,
	}, func(chunk ollama.ChatStreamResponse) error {
		if chunk.Message.Thinking != "" && onThinking != nil {
			return onThinking(chunk.Message.Thinking)
		}
		if chunk.Message.Content != "" {
			b.WriteString(chunk.Message.Content)
		}
		if chunk.Done {
			usage.PromptTokens = chunk.PromptEvalCount
			usage.EvalTokens = chunk.EvalCount
			usage.TotalTokens = usage.PromptTokens + usage.EvalTokens
			if chunk.DoneReason == "length" {
				truncated = true
			}
		}
		return nil
	})
	if err != nil {
		return "", usage, false, err
	}
	message := strings.TrimSpace(b.String())
	// 모델이 JSON 형태로 재응답하는 경우 message 필드만 추출
	if act, parseErr := parseAction(message); parseErr == nil && act.Type == "final" && act.Message != "" {
		message = strings.TrimSpace(act.Message)
	}
	if message == "" {
		message = strings.TrimSpace(draft)
	}
	if message == "" {
		return "", usage, false, apperrors.New(apperrors.KindModel, "orchestrator.streamFinalAnswer", "최종 응답이 비어 있습니다", nil)
	}
	if err := onChunk(message); err != nil {
		return "", usage, false, err
	}
	if truncated {
		message += "\n\n...(응답이 잘렸습니다)"
	}
	return message, usage, truncated, nil
}

func (a *Agent) notifyStatus(hooks RunHooks, status string) {
	if hooks.OnStatus != nil {
		hooks.OnStatus(status)
	}
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	for _, fence := range []string{"```json", "```"} {
		if strings.HasPrefix(s, fence) {
			s = strings.TrimPrefix(s, fence)
			if idx := strings.LastIndex(s, "```"); idx >= 0 {
				s = s[:idx]
			}
			return strings.TrimSpace(s)
		}
	}
	return s
}

func parseAction(raw string) (action, error) {
	raw = stripCodeFences(raw)

	// 소형 모델 대응: 하나의 객체에 final과 tool이 섞여 있거나 중복 키가 있는 경우 처리
	// Go의 json.Unmarshal은 동일 객체 내 중복 키가 있으면 마지막 키를 취한다.
	// 만약 "type":"final"이 앞에 있고 "type":"tool"이 뒤에 있다면 act.Type은 "tool"이 되지만,
	// "message" 필드는 고유하므로 그대로 남는다.
	if strings.Contains(raw, "\"type\":\"final\"") && strings.Contains(raw, "\"message\":") {
		var act action
		if err := json.Unmarshal([]byte(raw), &act); err == nil {
			// Type이 tool로 덮어써졌더라도 유효한 message가 있다면 final로 간주
			if act.Type == "tool" && act.Message != "" && !isFakeIntentMessage(act.Message) {
				act.Type = "final"
				return act, nil
			}
			if act.Type == "final" && act.Message != "" {
				return act, nil
			}
		}
	}

	act := action{}
	if err := json.Unmarshal([]byte(raw), &act); err == nil {
		return act, nil
	}

	// 폴백: 잘린 JSON 복구 시도 (Truncation Recovery)
	// 특히 DoneReason == "length" 인 경우 닫는 중괄호가 없을 수 있음
	if strings.Contains(raw, "\"type\":\"final\"") && strings.Contains(raw, "\"message\":") {
		// 단순 정규식이나 문자열 검색으로 message 값 추출 시도
		// "message":" 이후의 내용을 모두 취하고 마지막에 닫는 처리를 수동으로 시도
		msgStart := strings.Index(raw, "\"message\":")
		if msgStart >= 0 {
			valStart := msgStart + len("\"message\":")
			// 공백 및 따옴표 건너뛰기
			content := strings.TrimSpace(raw[valStart:])
			if strings.HasPrefix(content, "\"") {
				content = content[1:]
				// 만약 닫는 따옴표가 없다면 끝까지를 메시지로 간주
				lastQuote := strings.LastIndex(content, "\"")
				if lastQuote >= 0 {
					content = content[:lastQuote]
				}
				return action{Type: "final", Message: content}, nil
			}
		}
	}

	// 폴백: 첫 번째 { 부터 마지막 } 까지 직접 시도 (후행 텍스트 등 방해 요소 제거)
	first := strings.Index(raw, "{")
	last := strings.LastIndex(raw, "}")
	if first >= 0 && last > first {
		block := raw[first : last+1]
		var fallbackAct action
		if err := json.Unmarshal([]byte(block), &fallbackAct); err == nil && fallbackAct.Type != "" {
			return fallbackAct, nil
		}
	}

	// 다중 JSON 블록이 있는 경우 tool 타입 우선, 없으면 final
	all := extractAllJSONObjects(raw)
	for _, a := range all {
		if a.Type == "tool" {
			return a, nil
		}
	}
	for _, a := range all {
		if a.Type == "final" {
			return a, nil
		}
	}

	// 폴백: 첫 번째 블록 그대로 파싱
	block, ok := extractJSONObjectAt(raw, strings.Index(raw, "{"))
	if !ok {
		return action{}, apperrors.New(apperrors.KindModel, "orchestrator.parseAction", "JSON 블록을 찾지 못했습니다", nil)
	}
	if err := json.Unmarshal([]byte(block), &act); err != nil {
		return action{}, apperrors.New(apperrors.KindModel, "orchestrator.parseAction", "JSON 응답을 해석하지 못했습니다", err)
	}
	return act, nil
}

func extractAllJSONObjects(raw string) []action {
	var results []action
	pos := 0
	for pos < len(raw) {
		idx := strings.Index(raw[pos:], "{")
		if idx < 0 {
			break
		}
		start := pos + idx
		block, ok := extractJSONObjectAt(raw, start)
		if !ok {
			pos = start + 1
			continue
		}
		var act action
		if err := json.Unmarshal([]byte(block), &act); err == nil && act.Type != "" {
			results = append(results, act)
		}
		pos = start + len(block)
	}
	return results
}

func extractJSONObjectAt(raw string, start int) (string, bool) {
	if start < 0 || start >= len(raw) {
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
	if act.Arguments == nil {
		act.Arguments = map[string]any{}
	}
	tool := strings.ToLower(strings.TrimSpace(act.Tool))
	switch tool {
	case "file_read", "fileread", "read_file":
		if _, ok := act.Arguments["path"]; !ok {
			if strings.Contains(strings.ToLower(userPrompt), "readme.md") {
				act.Arguments["path"] = "README.md"
			}
		}
	case "file_edit", "fileedit", "edit_file":
		if _, ok := act.Arguments["path"]; !ok {
			if strings.Contains(strings.ToLower(userPrompt), "readme.md") {
				act.Arguments["path"] = "README.md"
			}
		}
	case "grep_search", "grepsearch", "grep":
		if _, ok := act.Arguments["pattern"]; !ok {
			if kw := extractKeyword(userPrompt); kw != "" {
				act.Arguments["pattern"] = kw
			}
		}
	}
	return act
}

var (
	reQuoted   = regexp.MustCompile(`"([^"]+)"`)
	reBacktick = regexp.MustCompile("`([^`]+)`")
)

func extractKeyword(prompt string) string {
	for _, re := range []*regexp.Regexp{reQuoted, reBacktick} {
		if m := re.FindStringSubmatch(prompt); len(m) > 1 {
			return m[1]
		}
	}
	return ""
}

var fakeIntentPatterns = []string{
	"도구를 사용", "api를 이용", "api를 사용",
	"확인하겠습니다", "조회하겠습니다", "검색하겠습니다",
	"호출하겠습니다", "가져오겠습니다", "불러오겠습니다",
	"확인합니다", "조회합니다", "검색합니다",
	"호출합니다", "가져옵니다", "사용합니다",
	"알아보겠습니다", "살펴보겠습니다", "알아봅니다",
	// 과거형
	"조회했습니다", "확인했습니다", "검색했습니다",
	"불러왔습니다", "가져왔습니다", "호출했습니다",
}

func isFakeIntentMessage(msg string) bool {
	lower := strings.ToLower(msg)
	for _, p := range fakeIntentPatterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func validateRequiredArgs(spec tools.Spec, args map[string]any) []string {
	req, ok := spec.InputSchema["required"].([]any)
	if !ok {
		return nil
	}
	var missing []string
	for _, r := range req {
		key, ok := r.(string)
		if !ok {
			continue
		}
		v, exists := args[key]
		if !exists {
			missing = append(missing, key)
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			missing = append(missing, key)
		}
	}
	return missing
}

func buildMissingHint(toolName string, missing []string) string {
	parts := make([]string, 0, len(missing))
	for _, k := range missing {
		parts = append(parts, fmt.Sprintf(`%q:"값"`, k))
	}
	return fmt.Sprintf(`{"type":"tool","tool":%q,"arguments":{%s}}`, toolName, strings.Join(parts, ","))
}

func isToolListQuery(prompt string) bool {
	lower := strings.ToLower(prompt)
	for _, kw := range []string{
		"도구 목록", "tool 목록", "mcp 도구", "사용 가능한 도구",
		"어떤 도구", "도구 리스트", "도구 종류",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func buildToolListMessage(specs []tools.Spec) string {
	var b strings.Builder
	b.WriteString("사용 가능한 도구 목록:\n\n")
	for i := range specs {
		b.WriteString("- ")
		b.WriteString(specs[i].Name)
		b.WriteString(": ")
		desc := specs[i].Description
		if len([]rune(desc)) > 60 {
			desc = string([]rune(desc)[:60]) + "…"
		}
		b.WriteString(desc)
		b.WriteByte('\n')
	}
	return b.String()
}

// buildSchemaHint는 도구 에러 피드백용 인자 형식 힌트를 생성한다.
func buildSchemaHint(toolName string, schema map[string]any) string {
	props, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	parts := make([]string, 0, len(required)+2)
	seen := map[string]bool{}
	for _, r := range required {
		k, ok := r.(string)
		if !ok {
			continue
		}
		parts = append(parts, fmt.Sprintf(`%q:"값"`, k))
		seen[k] = true
	}
	added := 0
	for k := range props {
		if seen[k] || added >= 2 {
			continue
		}
		parts = append(parts, fmt.Sprintf(`%q:"값"`, k))
		added++
	}
	return fmt.Sprintf(`{"type":"tool","tool":%q,"arguments":{%s}}`, toolName, strings.Join(parts, ","))
}

func toolCacheKey(toolName string, args map[string]any) string {
	b, _ := json.Marshal(args)
	return toolName + ":" + string(b)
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
