package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/ui"
)

const defaultPipeSystemPrompt = `You are a text processing tool. Process the input text according to the instruction. Output only the processed result — no explanations, no preamble, no markdown unless the instruction explicitly asks for it.`

func newPipeCmd() *cobra.Command {
	var systemPrompt string
	var preset string

	cmd := &cobra.Command{
		Use:   "pipe <instruction>",
		Short: "stdin 텍스트를 LLM으로 변환해 stdout으로 출력합니다",
		Example: `  cat data.txt | ollama-client pipe "Extract timestamps to JSON"
  journalctl | tail -50 | ollama-client pipe "Find the root cause of this failure"`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.pipe"); err != nil {
				return err
			}

			if !isPiped(cmd.InOrStdin()) {
				return apperrors.New(apperrors.KindUsage, "cmd.pipe",
					"stdin에 데이터가 없습니다. 파이프로 텍스트를 전달하세요 (예: cat file.txt | ollama-client pipe \"instruction\")", nil)
			}

			inputData, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.pipe", "stdin을 읽지 못했습니다", err)
			}
			inputText := strings.TrimSpace(string(inputData))
			if inputText == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.pipe", "stdin이 비어 있습니다", nil)
			}

			instruction := strings.TrimSpace(strings.Join(args, " "))
			sysPrompt := defaultPipeSystemPrompt
			switch {
			case systemPrompt != "":
				sysPrompt = systemPrompt
			case preset != "":
				p, ok := runtime.Config.Presets[preset]
				if !ok {
					return apperrors.New(apperrors.KindUsage, "cmd.pipe",
						fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다. 'preset list'로 저장된 프리셋을 확인하세요", preset), nil)
				}
				sysPrompt = p
			default:
				sysPrompt = prependAgentMD(runtime.AgentSystemPrompt, defaultPipeSystemPrompt)
			}

			userMsg := fmt.Sprintf("Text:\n%s\n\nInstruction: %s", inputText, instruction)

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("처리 중")
			defer terminal.StopStatus()

			var wroteOutput bool
			var responseBuilder strings.Builder
			var promptTokens, evalTokens int
			var truncated bool
			startTime := time.Now()

			err = client.ChatStream(ctx, ollama.ChatRequest{
				Model: runtime.Config.Model,
				Messages: []ollama.Message{
					{Role: "system", Content: sysPrompt},
					{Role: "user", Content: userMsg},
				},
				Stream: true,
				Think:  runtime.Config.Think,
			}, func(chunk ollama.ChatStreamResponse) error {
				if chunk.Message.Content != "" {
					if !wroteOutput {
						terminal.StopStatus()
						wroteOutput = true
					}
					responseBuilder.WriteString(chunk.Message.Content)
					return terminal.WriteOutput(chunk.Message.Content)
				}
				if chunk.Done {
					promptTokens = chunk.PromptEvalCount
					evalTokens = chunk.EvalCount
					if chunk.DoneReason == "length" {
						truncated = true
					}
				}
				return nil
			})
			if err != nil {
				return err
			}

			if wroteOutput {
				fmt.Fprintln(cmd.OutOrStdout())
			}
			if truncated {
				terminal.WriteErrorLine("경고: 응답이 컨텍스트 한도로 잘렸습니다")
			}

			duration := time.Since(startTime).Milliseconds()
			return writeUsageStats(cmd.ErrOrStderr(), orchestrator.UsageMetrics{
				PromptTokens: promptTokens,
				EvalTokens:   evalTokens,
				TotalTokens:  promptTokens + evalTokens,
				DurationMS:   duration,
			}, runtime.Config.ContextCharBudget, false)
		},
	}

	cmd.Flags().StringVar(&systemPrompt, "system", "", "시스템 프롬프트 오버라이드")
	cmd.Flags().StringVar(&preset, "preset", "", "저장된 프리셋 이름을 시스템 프롬프트로 사용")
	return cmd
}
