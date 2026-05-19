package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chzyer/readline"
	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/orchestrator"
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
			sessionCtx, err := prepareCommandSession(cmd, sessionID, forkSession, "chat")
			if err != nil {
				return err
			}
			runtime := sessionCtx.Runtime
			client := newOllamaClient(runtime)
			prompts := prompt.Load(runtime.Config)

			messages := make([]ollama.Message, 0, len(sessionCtx.History)+2)
			for _, msg := range sessionCtx.History {
				switch msg.Role {
				case "system", "user", "assistant":
					messages = append(messages, ollama.Message{Role: msg.Role, Content: msg.Content})
				}
			}

			if systemPrompt != "" {
				messages = append(messages, ollama.Message{Role: "system", Content: systemPrompt})
			} else if len(sessionCtx.History) == 0 && strings.TrimSpace(prompts.ChatSystem) != "" {
				messages = append(messages, ollama.Message{Role: "system", Content: prompts.ChatSystem})
			}

			// 인자가 있거나 파이프로 입력이 들어오면 단발성 실행
			if len(args) > 0 || isPiped(cmd.InOrStdin()) {
				userPrompt, err := resolvePrompt(args, cmd.InOrStdin())
				if err != nil {
					return err
				}
				return runChatStep(cmd, client, sessionCtx.Terminal, sessionCtx.Store, sessionCtx.Record, &messages, userPrompt, runtime)
			}

			// 인터랙티브 REPL 모드
			fmt.Fprintln(cmd.OutOrStdout(), "Ollama 인터랙티브 채팅 모드 (종료: exit, quit, Ctrl+C)")

			historyFile := filepath.Join(runtime.Config.SessionDir, ".chat_history")
			rl, err := readline.NewEx(&readline.Config{
				Prompt:          "> ",
				HistoryFile:     historyFile,
				InterruptPrompt: "^C",
				EOFPrompt:       "exit",
			})
			if err != nil {
				return err
			}
			defer rl.Close()

			for {
				line, err := rl.Readline()
				if err != nil { // io.EOF included
					break
				}

				input := strings.TrimSpace(line)
				if input == "" {
					continue
				}
				if input == "exit" || input == "quit" {
					break
				}

				if err := runChatStep(cmd, client, sessionCtx.Terminal, sessionCtx.Store, sessionCtx.Record, &messages, input, runtime); err != nil {
					sessionCtx.Terminal.WriteErrorLine("에러: " + err.Error())
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&systemPrompt, "system", "", "시스템 프롬프트")
	cmd.Flags().StringVar(&sessionID, "session", "", "이어갈 세션 ID")
	cmd.Flags().BoolVar(&forkSession, "fork-session", false, "기존 세션을 복제해 새 세션으로 실행")
	return cmd
}

func runChatStep(cmd *cobra.Command, client *ollama.Client, terminal *ui.Terminal, store *session.Store, record *session.Record, messages *[]ollama.Message, userPrompt string, runtime *app.Runtime) error {
	appendMessage(store, record, "user", "", userPrompt, nil)
	*messages = append(*messages, ollama.Message{
		Role:    "user",
		Content: userPrompt,
	})

	ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
	defer cancel()

	runtime.Logger.Debug("chat step started", "prompt_chars", len(userPrompt))
	terminal.StartStatus("모델 응답 대기 중")
	defer terminal.StopStatus()

	var wroteOutput bool
	var thinkingStarted, contentStarted bool
	var responseBuilder strings.Builder
	var promptTokens, evalTokens int
	startTime := time.Now()

	err := client.ChatStream(ctx, ollama.ChatRequest{
		Model:    runtime.Config.Model,
		Messages: *messages,
		Stream:   true,
		Think:    runtime.Config.Think,
	}, func(chunk ollama.ChatStreamResponse) error {
		if chunk.Message.Thinking != "" {
			if !thinkingStarted {
				thinkingStarted = true
				terminal.StopStatus()
				if err := terminal.WriteThinkingHeader(); err != nil {
					return err
				}
			}
			return terminal.WriteThinking(chunk.Message.Thinking)
		}
		if chunk.Message.Content != "" {
			if !wroteOutput {
				if thinkingStarted && !contentStarted {
					contentStarted = true
					_ = terminal.WriteThinkingEnd()
				}
				terminal.StopStatus()
			}
			wroteOutput = true
			responseBuilder.WriteString(chunk.Message.Content)
			if err := terminal.WriteOutput(chunk.Message.Content); err != nil {
				return err
			}
		}
		if chunk.Done {
			promptTokens = chunk.PromptEvalCount
			evalTokens = chunk.EvalCount
		}
		return nil
	})
	if err != nil {
		return err
	}

	if wroteOutput {
		fmt.Fprintln(cmd.OutOrStdout())
	}

	duration := time.Since(startTime).Milliseconds()
	if err := writeUsageStats(cmd.ErrOrStderr(), orchestrator.UsageMetrics{
		PromptTokens: promptTokens,
		EvalTokens:   evalTokens,
		TotalTokens:  promptTokens + evalTokens,
		DurationMS:   duration,
	}, runtime.Config.ContextCharBudget, false); err != nil {
		return err
	}

	assistantMsg := responseBuilder.String()
	*messages = append(*messages, ollama.Message{Role: "assistant", Content: assistantMsg})
	appendMessage(store, record, "assistant", "", assistantMsg, map[string]any{"trace_id": runtime.TraceID})
	return nil
}

func isPiped(in io.Reader) bool {
	if f, ok := in.(*os.File); ok {
		stat, err := f.Stat()
		if err != nil {
			return false
		}
		return (stat.Mode() & os.ModeCharDevice) == 0
	}
	return false
}

func readInput(in io.Reader) (string, error) {
	var line string
	if _, err := fmt.Fscanln(in, &line); err != nil {
		if err.Error() == "unexpected newline" {
			return "", nil
		}
		return "", err
	}
	return line, nil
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
