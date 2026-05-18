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
	"ollama_client/internal/prompt"
	"ollama_client/internal/session"
	"ollama_client/internal/ui"
)

func newChatCmd() *cobra.Command {
	var systemPrompt string
	var sessionID string
	var forkSession bool

	cmd := &cobra.Command{
		Use:   "chat [prompt]",
		Short: "Ollama 모델과 스트리밍 채팅을 실행합니다",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			userPrompt, err := resolvePrompt(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			if strings.TrimSpace(runtime.Config.Model) == "" {
				return apperrors.New(apperrors.KindConfig, "cmd.chat", "모델 이름이 비어 있습니다. --model 또는 config init으로 설정하세요", nil)
			}

			client := ollama.NewClient(runtime.Config.Host, runtime.Config.Timeout(), runtime.Logger)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)
			store := session.NewStore(runtime.Config.SessionDir)
			record, history, err := prepareSessionRecord(store, sessionID, forkSession, "chat", runtime.Config.Model, runtime.WorkDir, runtime.TraceID)
			if err != nil {
				return err
			}
			prompts := prompt.Load(runtime.Config)
			messages := make([]ollama.Message, 0, len(history)+2)
			for _, msg := range history {
				switch msg.Role {
				case "system", "user", "assistant":
					messages = append(messages, ollama.Message{Role: msg.Role, Content: msg.Content})
				}
			}
			appendMessage(store, record, "user", "", userPrompt, nil)
			if systemPrompt != "" {
				messages = append(messages, ollama.Message{
					Role:    "system",
					Content: systemPrompt,
				})
			} else if len(history) == 0 && strings.TrimSpace(prompts.ChatSystem) != "" {
				messages = append(messages, ollama.Message{
					Role:    "system",
					Content: prompts.ChatSystem,
				})
			}
			messages = append(messages, ollama.Message{
				Role:    "user",
				Content: userPrompt,
			})

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			runtime.Logger.Debug("chat started",
				"prompt_chars", len(userPrompt),
				"system_prompt_chars", len(systemPrompt),
			)
			terminal.StartStatus("모델 응답 대기 중")
			defer terminal.StopStatus()

			var wroteOutput bool
			var responseBuilder strings.Builder
			err = client.ChatStream(ctx, ollama.ChatRequest{
				Model:    runtime.Config.Model,
				Messages: messages,
				Stream:   true,
			}, func(chunk ollama.ChatStreamResponse) error {
				if chunk.Message.Content == "" {
					if chunk.Done && wroteOutput {
						_, writeErr := fmt.Fprintln(cmd.OutOrStdout())
						return writeErr
					}
					return nil
				}

				if !wroteOutput {
					terminal.StopStatus()
				}
				wroteOutput = true
				responseBuilder.WriteString(chunk.Message.Content)
				if writeErr := terminal.WriteOutput(chunk.Message.Content); writeErr != nil {
					return writeErr
				}
				if chunk.Done {
					_, writeErr := fmt.Fprintln(cmd.OutOrStdout())
					return writeErr
				}
				return nil
			})
			if err != nil {
				return err
			}

			runtime.Logger.Debug("chat finished")
			appendMessage(store, record, "assistant", "", responseBuilder.String(), map[string]any{"trace_id": runtime.TraceID})
			return nil
		},
	}

	cmd.Flags().StringVar(&systemPrompt, "system", "", "시스템 프롬프트")
	cmd.Flags().StringVar(&sessionID, "session", "", "이어갈 세션 ID")
	cmd.Flags().BoolVar(&forkSession, "fork-session", false, "기존 세션을 복제해 새 세션으로 실행")
	return cmd
}

func resolvePrompt(args []string, in io.Reader) (string, error) {
	if len(args) > 0 {
		return strings.TrimSpace(strings.Join(args, " ")), nil
	}

	stat, err := os.Stdin.Stat()
	if err != nil {
		return "", apperrors.New(apperrors.KindIO, "cmd.resolvePrompt", "stdin 상태를 읽지 못했습니다", err)
	}
	if (stat.Mode() & os.ModeCharDevice) != 0 {
		return "", apperrors.New(apperrors.KindUsage, "cmd.resolvePrompt", "프롬프트가 비어 있습니다. 인자 또는 stdin으로 입력하세요", nil)
	}

	data, err := io.ReadAll(in)
	if err != nil {
		return "", apperrors.New(apperrors.KindIO, "cmd.resolvePrompt", "stdin을 읽지 못했습니다", err)
	}

	prompt := strings.TrimSpace(string(data))
	if prompt == "" {
		return "", apperrors.New(apperrors.KindUsage, "cmd.resolvePrompt", "프롬프트가 비어 있습니다. 인자 또는 stdin으로 입력하세요", nil)
	}

	return prompt, nil
}
