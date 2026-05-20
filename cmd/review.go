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

var reviewFocusPrompts = map[string]string{
	"security":    "Focus on security vulnerabilities: injection, auth bypasses, unsafe data handling, exposed secrets.",
	"performance": "Focus on performance issues: unnecessary allocations, blocking calls, inefficient algorithms, missed caching.",
	"style":       "Focus on code style: naming, readability, consistency, dead code, overly complex logic.",
	"all":         "Cover correctness, security, performance, and style. Prioritize the most impactful issues.",
}

func newReviewCmd() *cobra.Command {
	var focus string

	cmd := &cobra.Command{
		Use:   "review [file]",
		Short: "코드나 diff를 리뷰합니다",
		Example: `  git diff HEAD~1 | ollama-client review
  ollama-client review ./new_feature.go
  ollama-client review --focus security ./auth.go
  git diff --staged | ollama-client review --focus performance`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.review"); err != nil {
				return err
			}

			focusPrompt, ok := reviewFocusPrompts[focus]
			if !ok {
				return apperrors.New(apperrors.KindUsage, "cmd.review",
					fmt.Sprintf("유효하지 않은 focus: '%s'. 가능한 값: all, security, performance, style", focus), nil)
			}

			baseSysPrompt := fmt.Sprintf(`You are a code reviewer. Review the given code or diff.
%s
Be specific: mention identifiers and line numbers when possible. Be concise and actionable.`, focusPrompt)
			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, baseSysPrompt)

			var content string
			var source string

			switch {
			case len(args) == 1:
				data, err := os.ReadFile(args[0])
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.review", "파일을 읽지 못했습니다", err)
				}
				content = string(data)
				source = args[0]
			case isPiped(cmd.InOrStdin()):
				data, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.review", "stdin을 읽지 못했습니다", err)
				}
				content = string(data)
				source = "diff"
			default:
				return apperrors.New(apperrors.KindUsage, "cmd.review",
					"파일 경로를 인자로 주거나 diff를 파이프로 전달하세요 (예: git diff HEAD~1 | ollama-client review)", nil)
			}

			content = strings.TrimSpace(content)
			if content == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.review", "내용이 비어 있습니다", nil)
			}

			userMsg := content
			if source != "diff" {
				userMsg = fmt.Sprintf("File: %s\n\n%s", source, content)
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("리뷰 중")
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

	cmd.Flags().StringVar(&focus, "focus", "all", "리뷰 집중 영역 (all|security|performance|style)")
	return cmd
}
