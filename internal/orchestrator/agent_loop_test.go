package orchestrator

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"ollama_client/internal/config"
	"ollama_client/internal/memory"
	"ollama_client/internal/ollama"
	"ollama_client/internal/prompt"
	"ollama_client/internal/rag"
	"ollama_client/internal/tools"
)

// fakeModelClient는 ModelClient 인터페이스의 테스트용 페이크다.
// 응답 순서, 실패 횟수, 스트리밍 응답을 스크립트로 주입할 수 있다.
type fakeModelClient struct {
	responses []ollama.ChatResponse
	idx       int
	failCount int // 처음 N회의 Chat 호출에서 오류를 반환
	failErrs  []error
	stream    ollama.ChatStreamResponse
	emb       []float32
	chatCalls int
	streamOn  bool
}

func (f *fakeModelClient) Chat(ctx context.Context, req ollama.ChatRequest) (ollama.ChatResponse, error) {
	f.chatCalls++
	if f.failCount > 0 {
		f.failCount--
		if len(f.failErrs) > 0 {
			e := f.failErrs[0]
			f.failErrs = f.failErrs[1:]
			return ollama.ChatResponse{}, e
		}
		return ollama.ChatResponse{}, errors.New("model failure")
	}
	if f.idx < len(f.responses) {
		r := f.responses[f.idx]
		f.idx++
		return r, nil
	}
	return ollama.ChatResponse{Message: ollama.Message{Content: `{"type":"final","message":"ok"}`}}, nil
}

func (f *fakeModelClient) ChatStream(ctx context.Context, req ollama.ChatRequest, onChunk func(ollama.ChatStreamResponse) error) error {
	f.streamOn = true
	return onChunk(f.stream)
}

func (f *fakeModelClient) GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error) {
	return nil, nil
}

func newTestAgent(client ModelClient) *Agent {
	return &Agent{
		Client:   client,
		Registry: tools.NewRegistry(),
		Memory:   memory.NewManager(12000, 0, 40),
		RAG:      rag.Index{},
		Config: config.Config{
			Model:                 "test-model",
			MaxSteps:              6,
			ContextCharBudget:     12000,
			DisableRAG:            true,
			RequestTimeoutSeconds: 5,
		},
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		WorkDir: "/tmp",
		Prompts: prompt.Set{},
		// 테스트에서 재시도 대기 시간을 없애 빠르게 검증한다.
		retryDelay: 0,
	}
}

func TestAgentRun_FinalAnswer(t *testing.T) {
	f := &fakeModelClient{responses: []ollama.ChatResponse{
		{Message: ollama.Message{Content: `{"type":"final","message":"안녕"}`}},
	}}
	a := newTestAgent(f)

	got, err := a.Run(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got != "안녕" {
		t.Errorf("Run() = %q, want 안녕", got)
	}
	if f.chatCalls != 1 {
		t.Errorf("chatCalls = %d, want 1", f.chatCalls)
	}
}

func TestAgentRun_EmptyModel(t *testing.T) {
	a := newTestAgent(&fakeModelClient{})
	a.Config.Model = ""
	if _, err := a.Run(context.Background(), "hello"); err == nil {
		t.Error("모델 이름이 비어 있으면 오류를 반환해야 함")
	}
}

func TestAgentRun_ParseFallbackThenFinal(t *testing.T) {
	// 첫 응답은 JSON이 아닌 일반 텍스트(파싱 실패) → 즉시 재시도가 final을 반환
	f := &fakeModelClient{responses: []ollama.ChatResponse{
		{Message: ollama.Message{Content: `이해했습니다`}},
		{Message: ollama.Message{Content: `{"type":"final","message":"정상"}`}},
	}}
	a := newTestAgent(f)

	got, err := a.Run(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got != "정상" {
		t.Errorf("Run() = %q, want 정상", got)
	}
	if f.chatCalls != 2 {
		t.Errorf("chatCalls = %d, want 2 (파싱 실패 후 재시도)", f.chatCalls)
	}
}

func TestAgentRun_ModelRetryAfterError(t *testing.T) {
	// 첫 Chat에서 오류 → callModel이 2차 재시도에서 final을 얻음
	f := &fakeModelClient{
		failCount: 1,
		responses: []ollama.ChatResponse{
			{Message: ollama.Message{Content: `{"type":"final","message":"복구됨"}`}},
		},
	}
	a := newTestAgent(f)

	got, err := a.Run(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got != "복구됨" {
		t.Errorf("Run() = %q, want 복구됨", got)
	}
	if f.chatCalls != 2 {
		t.Errorf("chatCalls = %d, want 2 (오류 후 재시도)", f.chatCalls)
	}
}

func TestAgentRun_AllModelAttemptsFail(t *testing.T) {
	f := &fakeModelClient{failCount: 3}
	a := newTestAgent(f)

	if _, err := a.Run(context.Background(), "hello"); err == nil {
		t.Error("모든 모델 시도가 실패하면 오류를 반환해야 함")
	}
}

func TestAgentRun_StreamFinalAnswer(t *testing.T) {
	f := &fakeModelClient{
		responses: []ollama.ChatResponse{
			{Message: ollama.Message{Content: `{"type":"final","message":"초안"}`}},
		},
		stream: ollama.ChatStreamResponse{
			Message:         ollama.Message{Content: "스트리밍 답변"},
			Done:            true,
			EvalCount:       10,
			PromptEvalCount: 5,
		},
	}
	a := newTestAgent(f)

	var streamed string
	result, err := a.RunDetailedWithHooks(context.Background(), "hello", RunHooks{
		OnFinalChunk: func(s string) error { streamed = s; return nil },
	})
	if err != nil {
		t.Fatalf("RunDetailedWithHooks() error = %v", err)
	}
	if !f.streamOn {
		t.Error("OnFinalChunk가 주어지면 ChatStream이 호출되어야 함")
	}
	if result.Message != "스트리밍 답변" {
		t.Errorf("Message = %q, want 스트리밍 답변", result.Message)
	}
	if streamed != "스트리밍 답변" {
		t.Errorf("OnFinalChunk 수신 = %q, want 스트리밍 답변", streamed)
	}
	if result.Usage.TotalTokens != 15 {
		t.Errorf("TotalTokens = %d, want 15 (prompt 5 + eval 10)", result.Usage.TotalTokens)
	}
}

func TestAgentRun_UsageAccumulated(t *testing.T) {
	f := &fakeModelClient{responses: []ollama.ChatResponse{
		{Message: ollama.Message{Content: `{"type":"final","message":"ok"}`}, PromptEvalCount: 3, EvalCount: 7},
	}}
	a := newTestAgent(f)

	result, err := a.RunDetailed(context.Background(), "hello")
	if err != nil {
		t.Fatalf("RunDetailed() error = %v", err)
	}
	if result.Usage.PromptTokens != 3 || result.Usage.EvalTokens != 7 {
		t.Errorf("usage = %+v, want prompt 3 eval 7", result.Usage)
	}
}

func TestAgentRun_MaxStepsExceeded(t *testing.T) {
	// 모델이 항상 미등록 도구를 호출 → 도구 실행이 실패해 단계를 소진
	toolResp := ollama.ChatResponse{
		Message: ollama.Message{Content: `{"type":"tool","tool":"unknown_tool","arguments":{}}`},
	}
	f := &fakeModelClient{responses: []ollama.ChatResponse{toolResp, toolResp, toolResp}}
	a := newTestAgent(f)
	a.Config.MaxSteps = 3

	_, err := a.RunDetailed(context.Background(), "hello")
	if err == nil {
		t.Fatal("최대 단계 초과 시 오류를 반환해야 함")
	}
	if !strings.Contains(err.Error(), "최대 단계") {
		t.Errorf("오류 메시지 = %q, want 최대 단계 포함", err.Error())
	}
}
