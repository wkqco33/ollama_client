package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/config"
	"ollama_client/internal/ollama"
	"ollama_client/internal/session"
	"ollama_client/internal/ui"
)

// fakeModelClient는 ModelClient 인터페이스의 테스트용 페이크다.
// 스트리밍 청크, Chat 응답, 모델 목록, pull 진행을 스크립트로 주입할 수 있다.
type fakeModelClient struct {
	chatResp    ollama.ChatResponse
	chatErr     error
	streamChunk ollama.ChatStreamResponse
	streamErr   error
	models      []ollama.ModelInfo
	listErr     error
	pullErr     error
	pullCalls   int
	chatCalls   int
	streamCalls int
	emb         []float32
}

func (f *fakeModelClient) Chat(ctx context.Context, req ollama.ChatRequest) (ollama.ChatResponse, error) {
	f.chatCalls++
	return f.chatResp, f.chatErr
}

func (f *fakeModelClient) ChatStream(ctx context.Context, req ollama.ChatRequest, onChunk func(ollama.ChatStreamResponse) error) error {
	f.streamCalls++
	if f.streamErr != nil {
		return f.streamErr
	}
	return onChunk(f.streamChunk)
}

func (f *fakeModelClient) ListModels(ctx context.Context) ([]ollama.ModelInfo, error) {
	return f.models, f.listErr
}

func (f *fakeModelClient) PullModel(ctx context.Context, name string, onProgress func(ollama.PullProgress)) error {
	f.pullCalls++
	return f.pullErr
}

func (f *fakeModelClient) GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error) {
	return f.emb, nil
}

func newTestTerminal() (*ui.Terminal, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return ui.NewTerminal(&out, &errOut, false), &out, &errOut
}

func newTestWcliCtx(out, errOut io.Writer) *wcli.Context {
	return &wcli.Context{Context: withWriters(context.Background(), out, errOut)}
}

func newTestRuntime() *app.Runtime {
	cfg := config.Default()
	cfg.Model = "test-model"
	cfg.SessionDir = ""
	return &app.Runtime{
		Config:  cfg,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		TraceID: "trace-1",
		WorkDir: "/tmp",
	}
}

// ─── streamChat ──────────────────────────────────────────────────────────────

func TestStreamChat_WritesContentAndUsage(t *testing.T) {
	client := &fakeModelClient{streamChunk: ollama.ChatStreamResponse{
		Message:         ollama.Message{Content: "hello"},
		Done:            true,
		PromptEvalCount: 5,
		EvalCount:       3,
	}}
	terminal, out, _ := newTestTerminal()
	var usageOut bytes.Buffer

	usage, truncated, err := streamChat(context.Background(), client, terminal, &usageOut, ollama.ChatRequest{})
	if err != nil {
		t.Fatalf("streamChat() error = %v", err)
	}
	if out.String() != "hello" {
		t.Errorf("out = %q, want hello", out.String())
	}
	if truncated {
		t.Error("truncated should be false")
	}
	if usage.PromptTokens != 5 || usage.EvalTokens != 3 || usage.TotalTokens != 8 {
		t.Errorf("usage = %+v", usage)
	}
}

func TestStreamChat_Truncated(t *testing.T) {
	client := &fakeModelClient{streamChunk: ollama.ChatStreamResponse{
		Message:    ollama.Message{Content: "x"},
		Done:       true,
		DoneReason: "length",
	}}
	terminal, _, _ := newTestTerminal()
	_, truncated, err := streamChat(context.Background(), client, terminal, io.Discard, ollama.ChatRequest{})
	if err != nil {
		t.Fatalf("streamChat() error = %v", err)
	}
	if !truncated {
		t.Error("truncated should be true for length done_reason")
	}
}

func TestStreamChat_Error(t *testing.T) {
	client := &fakeModelClient{streamErr: errors.New("boom")}
	terminal, _, _ := newTestTerminal()
	_, _, err := streamChat(context.Background(), client, terminal, io.Discard, ollama.ChatRequest{})
	if err == nil {
		t.Fatal("streamChat() should propagate error")
	}
}

// ─── generateText ─────────────────────────────────────────────────────────────

func TestGenerateText_ReturnsContent(t *testing.T) {
	client := &fakeModelClient{chatResp: ollama.ChatResponse{
		Message:    ollama.Message{Content: "result"},
		DoneReason: "stop",
	}}
	terminal, _, _ := newTestTerminal()
	content, truncated, err := generateText(context.Background(), client, terminal, "m", "sys", "user", "status")
	if err != nil {
		t.Fatalf("generateText() error = %v", err)
	}
	if content != "result" {
		t.Errorf("content = %q, want result", content)
	}
	if truncated {
		t.Error("truncated should be false")
	}
}

func TestGenerateText_Truncated(t *testing.T) {
	client := &fakeModelClient{chatResp: ollama.ChatResponse{
		Message:    ollama.Message{Content: "x"},
		DoneReason: "length",
	}}
	terminal, _, _ := newTestTerminal()
	_, truncated, err := generateText(context.Background(), client, terminal, "m", "sys", "user", "status")
	if err != nil {
		t.Fatalf("generateText() error = %v", err)
	}
	if !truncated {
		t.Error("truncated should be true")
	}
}

func TestGenerateText_Error(t *testing.T) {
	client := &fakeModelClient{chatErr: errors.New("boom")}
	terminal, _, _ := newTestTerminal()
	_, _, err := generateText(context.Background(), client, terminal, "m", "sys", "user", "status")
	if err == nil {
		t.Fatal("generateText() should propagate error")
	}
}

// ─── ensureModelAvailable ─────────────────────────────────────────────────────

func TestEnsureModelAvailable_AlreadyInstalled(t *testing.T) {
	client := &fakeModelClient{models: []ollama.ModelInfo{{Name: "test-model:latest"}}}
	terminal, _, _ := newTestTerminal()
	if err := ensureModelAvailable(context.Background(), client, terminal, "test-model"); err != nil {
		t.Fatalf("ensureModelAvailable() error = %v", err)
	}
	if client.pullCalls != 0 {
		t.Errorf("pullCalls = %d, want 0", client.pullCalls)
	}
}

func TestEnsureModelAvailable_ListErrorIsIgnored(t *testing.T) {
	client := &fakeModelClient{listErr: errors.New("server down")}
	terminal, _, _ := newTestTerminal()
	if err := ensureModelAvailable(context.Background(), client, terminal, "test-model"); err != nil {
		t.Fatalf("ensureModelAvailable() should ignore list error, got %v", err)
	}
}

// fakeInteractor는 ui.Interactor의 테스트용 페이크다.
type fakeInteractor struct {
	confirmResult bool
	confirmErr    error
	confirmCalls  int
}

func (f *fakeInteractor) Confirm(title string) (bool, error) {
	f.confirmCalls++
	return f.confirmResult, f.confirmErr
}
func (f *fakeInteractor) ConfirmToolExecution(tool string, args map[string]any) (bool, error) {
	return f.confirmResult, f.confirmErr
}
func (f *fakeInteractor) SelectFromList(title string, items []string) (int, error) {
	return 0, nil
}

func TestEnsureModelAvailable_ConfirmAndPull(t *testing.T) {
	client := &fakeModelClient{models: []ollama.ModelInfo{{Name: "other:latest"}}}
	interactor := &fakeInteractor{confirmResult: true}
	if err := ensureModelAvailable(context.Background(), client, interactor, "test-model"); err != nil {
		t.Fatalf("ensureModelAvailable() error = %v", err)
	}
	if interactor.confirmCalls != 1 {
		t.Errorf("confirmCalls = %d, want 1", interactor.confirmCalls)
	}
	if client.pullCalls != 1 {
		t.Errorf("pullCalls = %d, want 1", client.pullCalls)
	}
}

func TestEnsureModelAvailable_Decline(t *testing.T) {
	client := &fakeModelClient{models: []ollama.ModelInfo{{Name: "other:latest"}}}
	interactor := &fakeInteractor{confirmResult: false}
	err := ensureModelAvailable(context.Background(), client, interactor, "test-model")
	if err == nil {
		t.Fatal("ensureModelAvailable() should error when user declines")
	}
	if client.pullCalls != 0 {
		t.Errorf("pullCalls = %d, want 0", client.pullCalls)
	}
}

func TestEnsureModelAvailable_ConfirmError(t *testing.T) {
	client := &fakeModelClient{models: []ollama.ModelInfo{{Name: "other:latest"}}}
	interactor := &fakeInteractor{confirmErr: errors.New("abort")}
	if err := ensureModelAvailable(context.Background(), client, interactor, "test-model"); err == nil {
		t.Fatal("ensureModelAvailable() should propagate confirm error")
	}
}

func TestEnsureEmbeddingModelAvailable_ConfirmAndPull(t *testing.T) {
	client := &fakeModelClient{models: []ollama.ModelInfo{{Name: "other:latest"}}}
	interactor := &fakeInteractor{confirmResult: true}
	if err := ensureEmbeddingModelAvailable(context.Background(), client, interactor, "nomic-embed-text"); err != nil {
		t.Fatalf("ensureEmbeddingModelAvailable() error = %v", err)
	}
	if client.pullCalls != 1 {
		t.Errorf("pullCalls = %d, want 1", client.pullCalls)
	}
}

func TestEnsureEmbeddingModelAvailable_ListError(t *testing.T) {
	client := &fakeModelClient{listErr: errors.New("down")}
	interactor := &fakeInteractor{}
	if err := ensureEmbeddingModelAvailable(context.Background(), client, interactor, "nomic-embed-text"); err == nil {
		t.Fatal("ensureEmbeddingModelAvailable() should propagate list error")
	}
}

// ─── runChatStep ─────────────────────────────────────────────────────────────

func TestRunChatStep_AppendsMessages(t *testing.T) {
	client := &fakeModelClient{streamChunk: ollama.ChatStreamResponse{
		Message: ollama.Message{Content: "답변"},
		Done:    true,
	}}
	terminal, out, _ := newTestTerminal()
	ctx := newTestWcliCtx(out, io.Discard)
	runtime := newTestRuntime()
	store := session.NewStore(t.TempDir())
	record, err := store.Create("chat", runtime.Config.Model, runtime.WorkDir, runtime.TraceID)
	if err != nil {
		t.Fatalf("store.Create() error = %v", err)
	}
	messages := []ollama.Message{{Role: "user", Content: "질문"}}

	err = runChatStep(ctx, client, terminal, store, record, &messages, "질문", runtime, nil)
	if err != nil {
		t.Fatalf("runChatStep() error = %v", err)
	}
	if len(messages) != 3 {
		t.Fatalf("messages len = %d, want 3 (user+user+assistant)", len(messages))
	}
	if messages[2].Role != "assistant" || messages[2].Content != "답변" {
		t.Errorf("last message = %+v", messages[2])
	}
	if !strings.Contains(out.String(), "답변") {
		t.Errorf("out = %q, want 답변", out.String())
	}
}

func TestRunChatStep_StreamError(t *testing.T) {
	client := &fakeModelClient{streamErr: errors.New("boom")}
	terminal, out, _ := newTestTerminal()
	ctx := newTestWcliCtx(out, io.Discard)
	runtime := newTestRuntime()
	store := session.NewStore(t.TempDir())
	record, err := store.Create("chat", runtime.Config.Model, runtime.WorkDir, runtime.TraceID)
	if err != nil {
		t.Fatalf("store.Create() error = %v", err)
	}
	messages := []ollama.Message{}

	if err := runChatStep(ctx, client, terminal, store, record, &messages, "질문", runtime, nil); err == nil {
		t.Fatal("runChatStep() should propagate stream error")
	}
}
