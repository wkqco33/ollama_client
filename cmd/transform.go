package cmd

import (
	"context"
	"fmt"
	"io"
	"time"

	"ollama_client/internal/ollama"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/ui"
)

// streamChat은 채팅 응답을 스트리밍으로 터미널에 출력한다.
// 토큰 사용량과 컨텍스트 절단 여부(truncated)를 반환한다.
func streamChat(ctx context.Context, client ModelClient, terminal *ui.Terminal, out io.Writer, req ollama.ChatRequest) (orchestrator.UsageMetrics, bool, error) {
	var usage orchestrator.UsageMetrics
	var truncated bool
	var wrote bool
	start := time.Now()

	err := client.ChatStream(ctx, req, func(chunk ollama.ChatStreamResponse) error {
		if chunk.Message.Content != "" {
			if !wrote {
				terminal.StopStatus()
				wrote = true
			}
			if err := terminal.WriteOutput(chunk.Message.Content); err != nil {
				return err
			}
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
		return usage, truncated, err
	}
	if wrote {
		fmt.Fprintln(out)
	}
	usage.DurationMS = time.Since(start).Milliseconds()
	return usage, truncated, nil
}

// generateText는 비스트리밍 단발성 생성을 수행하고 원본 콘텐츠를 반환한다.
// truncated는 응답이 컨텍스트 한도로 잘렸는지를 나타낸다.
func generateText(ctx context.Context, client ModelClient, terminal *ui.Terminal, model, sysPrompt, userMsg, status string) (string, bool, error) {
	terminal.StartStatus(status)
	resp, err := client.Chat(ctx, ollama.ChatRequest{
		Model: model,
		Messages: []ollama.Message{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: userMsg},
		},
		Stream: false,
	})
	terminal.StopStatus()
	if err != nil {
		return "", false, err
	}

	return resp.Message.Content, resp.DoneReason == "length", nil
}
