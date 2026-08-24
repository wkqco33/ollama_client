package cmd

import (
	"context"

	"ollama_client/internal/ollama"
)

// ModelClient는 cmd 계층이 사용하는 Ollama 클라이언트 인터페이스다.
// 테스트에서 페이크로 교체한다.
type ModelClient interface {
	Chat(ctx context.Context, req ollama.ChatRequest) (ollama.ChatResponse, error)
	ChatStream(ctx context.Context, req ollama.ChatRequest, onChunk func(ollama.ChatStreamResponse) error) error
	ListModels(ctx context.Context) ([]ollama.ModelInfo, error)
	PullModel(ctx context.Context, name string, onProgress func(ollama.PullProgress)) error
	GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error)
}
