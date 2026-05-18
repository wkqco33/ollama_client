package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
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
			userPrompt, err := resolvePrompt(args, cmd.InOrStdin())
			if err != nil {
				return err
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

			agent := orchestrator.Agent{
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

			totalTimeout := runtime.Config.Timeout() * time.Duration(runtime.Config.MaxSteps+2)
			ctx, cancel := context.WithTimeout(cmd.Context(), totalTimeout)
			defer cancel()

			store := session.NewStore(runtime.Config.SessionDir)
			record, history, err := prepareSessionRecord(store, sessionID, forkSession, "run", runtime.Config.Model, runtime.WorkDir, runtime.TraceID)
			if err != nil {
				return err
			}
			for _, msg := range history {
				mem.Import(msg.Role, msg.Name, msg.Content)
			}
			appendMessage(store, record, "user", "", userPrompt, nil)

			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)
			terminal.StartStatus("에이전트 실행 준비 중")
			defer terminal.StopStatus()
			var streamed bool
			runResult, err := agent.RunDetailedWithHooks(ctx, userPrompt, orchestrator.RunHooks{
				OnStatus: func(status string) {
					terminal.UpdateStatus(status)
				},
				OnFinalChunk: func(chunk string) error {
					streamed = true
					return terminal.WriteOutput(chunk)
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
				if _, err := fmt.Fprintln(cmd.OutOrStdout()); err != nil {
					return err
				}
			} else if _, err := fmt.Fprintln(cmd.OutOrStdout(), strings.TrimSpace(runResult.Message)); err != nil {
				return err
			}
			if rootState.ShowTrace {
				if _, err := fmt.Fprintln(cmd.ErrOrStderr(), formatTraceSummary(runResult.Traces)); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "이어갈 세션 ID")
	cmd.Flags().BoolVar(&forkSession, "fork-session", false, "기존 세션을 복제해 새 세션으로 실행")
	return cmd
}
