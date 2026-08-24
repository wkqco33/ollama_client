package cmd

import (
	"context"

	"ollama_client/internal/ollama"
)

// ModelClient는 cmd 계층이 의존하는 Ollama 클라이언트 인터페이스다.
// *ollama.Client가 이를 구현하며, 테스트에서는 페이크 구현으로 교체해
// streamChat/generateText/runChatStep/ensureModelAvailable 등을 단위 검증할 수 있다.
// GetEmbeddings를 포함해 rag.Embedder 인터페이스도 함께 충족한다.
type ModelClient interface {
	Chat(ctx context.Context, req ollama.ChatRequest) (ollama.ChatResponse, error)
	ChatStream(ctx context.Context, req ollama.ChatRequest, onChunk func(ollama.ChatStreamResponse) error) error
	ListModels(ctx context.Context) ([]ollama.ModelInfo, error)
	PullModel(ctx context.Context, name string, onProgress func(ollama.PullProgress)) error
	GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error)
}
