package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/chzyer/readline"
	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/mcp"
	"ollama_client/internal/memory"
	"ollama_client/internal/ollama"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/prompt"
	"ollama_client/internal/rag"
	"ollama_client/internal/session"
	"ollama_client/internal/tools"
	"ollama_client/internal/ui"
)

func newRunCmd() *cobra.Command {
	var sessionID string
	var forkSession bool
	cmd := &cobra.Command{
		Use:   "run [prompt]",
		Short: "도구/RAG/MCP를 포함한 에이전트 실행",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			if strings.TrimSpace(runtime.Config.Model) == "" {
				return apperrors.New(apperrors.KindConfig, "cmd.run", "모델 이름이 비어 있습니다. --model 또는 config init으로 설정하세요", nil)
			}

			client := ollama.NewClient(runtime.Config.Host, runtime.Config.Timeout(), runtime.Logger)
			registry := tools.NewRegistry(tools.Builtin(runtime.Config)...)
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			defer manager.Close()
			for _, tool := range manager.ToolAdapters(cmd.Context()) {
				registry.Add(tool)
			}

			index, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				return err
			}
			prompts := prompt.Load(runtime.Config)
			mem := memory.NewManager(runtime.Config.ContextCharBudget)

			agent := &orchestrator.Agent{
				Client:   client,
				Registry: registry,
				Memory:   mem,
				RAG:      index,
				Config:   runtime.Config,
				Logger:   runtime.Logger,
				WorkDir:  runtime.WorkDir,
				TraceID:  runtime.TraceID,
				Prompts:  prompts,
			}

			store := session.NewStore(runtime.Config.SessionDir)
			record, history, err := prepareSessionRecord(store, sessionID, forkSession, "run", runtime.Config.Model, runtime.WorkDir, runtime.TraceID)
			if err != nil {
				return err
			}
			for _, msg := range history {
				mem.Import(msg.Role, msg.Name, msg.Content)
			}

			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			// 인자가 있거나 파이프로 입력이 들어오면 단발성 실행
			if len(args) > 0 || isPiped(cmd.InOrStdin()) {
				userPrompt, err := resolvePrompt(args, cmd.InOrStdin())
				if err != nil {
					return err
				}
				return runAgentStep(cmd, agent, terminal, store, record, userPrompt, runtime)
			}

			// 인터랙티브 REPL 모드
			fmt.Fprintln(cmd.OutOrStdout(), "Ollama 에이전트 인터랙티브 모드 (종료: exit, quit, Ctrl+C)")
			historyFile := filepath.Join(runtime.Config.SessionDir, ".run_history")
			rl, err := readline.NewEx(&readline.Config{
				Prompt:          "agent> ",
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
				if err != nil {
					break
				}
				input := strings.TrimSpace(line)
				if input == "" {
					continue
				}
				if input == "exit" || input == "quit" {
					break
				}

				if err := runAgentStep(cmd, agent, terminal, store, record, input, runtime); err != nil {
					terminal.WriteErrorLine("에러: " + err.Error())
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "이어갈 세션 ID")
	cmd.Flags().BoolVar(&forkSession, "fork-session", false, "기존 세션을 복제해 새 세션으로 실행")
	return cmd
}

func runAgentStep(cmd *cobra.Command, agent *orchestrator.Agent, terminal *ui.Terminal, store *session.Store, record *session.Record, userPrompt string, runtime *app.Runtime) error {
	appendMessage(store, record, "user", "", userPrompt, nil)

	totalTimeout := runtime.Config.Timeout() * time.Duration(runtime.Config.MaxSteps+2)
	ctx, cancel := context.WithTimeout(cmd.Context(), totalTimeout)
	defer cancel()

	terminal.StartStatus("에이전트 실행 중")
	defer terminal.StopStatus()

	var streamed bool
	runResult, err := agent.RunDetailedWithHooks(ctx, userPrompt, orchestrator.RunHooks{
		OnStatus: func(status string) {
			terminal.UpdateStatus(status)
		},
		OnFinalChunk: func(chunk string) error {
			if !streamed {
				terminal.StopStatus()
			}
			streamed = true
			return terminal.WriteOutput(chunk)
		},
		OnToolApproval: func(tool string, args map[string]any) (bool, error) {
			return terminal.ConfirmToolExecution(tool, args)
		},
	})
	if err != nil {
		return err
	}
	if record != nil {
		tracePayload, _ := json.Marshal(runResult.Traces)
		appendMessage(store, record, "assistant", "", runResult.Message, map[string]any{"trace_id": runtime.TraceID, "traces": json.RawMessage(tracePayload)})
	}

	if streamed {
		fmt.Fprintln(cmd.OutOrStdout())
	} else {
		if err := terminal.WriteLongOutput(strings.TrimSpace(runResult.Message)); err != nil {
			return err
		}
	}

	if rootState.ShowTrace {
		fmt.Fprintln(cmd.ErrOrStderr(), formatTraceSummary(runResult.Traces))
	}

	// 토큰 사용량 정보 출력
	fmt.Fprintf(cmd.ErrOrStderr(), "\n[Stats] Prompt: %d, Eval: %d, Total: %d, Max: %d, Time: %dms\n",
		runResult.Usage.PromptTokens, runResult.Usage.EvalTokens, runResult.Usage.TotalTokens, runtime.Config.ContextCharBudget, runResult.Usage.DurationMS)

	return nil
}
