package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/ui"
)

const explainSystemPrompt = `You are a code and error explanation assistant. Explain the given content clearly and concisely.
Cover: what it does, how it works, and any important details a developer should know.
Be specific and practical. Avoid restating the obvious.`

func newExplainCmd() *cobra.Command {
	var lang string

	cmd := &cobra.Command{
		Use:   "explain [file]",
		Short: "코드나 에러를 분석해 설명합니다",
		Example: `  cat crash.log | ollama-client explain
  ollama-client explain ./internal/orchestrator/agent.go
  ollama-client explain --lang ko ./main.go`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.explain"); err != nil {
				return err
			}

			var content string
			var source string

			switch {
			case len(args) == 1:
				data, err := os.ReadFile(args[0])
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.explain", "파일을 읽지 못했습니다", err)
				}
				content = string(data)
				source = args[0]
			case isPiped(cmd.InOrStdin()):
				data, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.explain", "stdin을 읽지 못했습니다", err)
				}
				content = string(data)
				source = "stdin"
			default:
				return apperrors.New(apperrors.KindUsage, "cmd.explain",
					"파일 경로를 인자로 주거나 stdin으로 내용을 전달하세요 (예: cat file.go | ollama-client explain)", nil)
			}

			content = strings.TrimSpace(content)
			if content == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.explain", "내용이 비어 있습니다", nil)
			}

			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, explainSystemPrompt)
			if lang != "" {
				sysPrompt += "\nRespond in " + lang + "."
			}

			userMsg := content
			if source != "stdin" {
				userMsg = fmt.Sprintf("File: %s\n\n%s", source, content)
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("분석 중")
			defer terminal.StopStatus()

			var wroteOutput bool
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
					return terminal.WriteOutput(chunk.Message.Content)
				}
				return nil
			})
			if err != nil {
				return err
			}
			if wroteOutput {
				fmt.Fprintln(cmd.OutOrStdout())
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&lang, "lang", "", "응답 언어 (예: Korean, English, Japanese)")
	return cmd
}
