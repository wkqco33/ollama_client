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
	"ollama_client/internal/mcp"
	"ollama_client/internal/memory"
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
	var dryRun bool
	var format string
	var schemaPath string
	cmd := &cobra.Command{
		Use:   "run [prompt]",
		Short: "도구/RAG/MCP를 포함한 에이전트 실행",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionCtx, err := prepareCommandSession(cmd, sessionID, forkSession, "run")
			if err != nil {
				return err
			}
			runtime := sessionCtx.Runtime
			client := newOllamaClient(runtime)
			if err := ensureModelAvailable(cmd.Context(), client, sessionCtx.Terminal, runtime.Config.Model); err != nil {
				return err
			}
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
			prompts.OrchestratorSystem = prependAgentMD(runtime.AgentSystemPrompt, prompts.OrchestratorSystem)
			mem := memory.NewManager(runtime.Config.ContextCharBudget, runtime.Config.MaxToolsInPrompt, runtime.Config.MemoryRecentLimit)

			formatVal, err := parseFormatFlags(format, schemaPath)
			if err != nil {
				return err
			}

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
				Format:   formatVal,
			}

			for _, msg := range sessionCtx.History {
				mem.Import(msg.Role, msg.Name, msg.Content)
			}

			// 인자가 있거나 파이프로 입력이 들어오면 단발성 실행
			if len(args) > 0 || isPiped(cmd.InOrStdin()) {
				userPrompt, err := resolvePrompt(args, cmd.InOrStdin())
				if err != nil {
					return err
				}
				return runAgentStep(cmd, agent, sessionCtx.Terminal, sessionCtx.Store, sessionCtx.Record, userPrompt, runtime, dryRun)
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

				if strings.HasPrefix(input, "/") {
					parts := strings.Fields(input)
					switch parts[0] {
					case "/help":
						fmt.Fprintln(cmd.OutOrStdout(), runSlashHelp)
					case "/tools":
						slashPrintTools(cmd.OutOrStdout(), agent.Registry.Specs())
					case "/clear":
						agent.Memory = memory.NewManager(runtime.Config.ContextCharBudget, runtime.Config.MaxToolsInPrompt, runtime.Config.MemoryRecentLimit)
						sessionCtx.Terminal.WriteErrorLine("메모리가 초기화됐습니다.")
					case "/model":
						if len(parts) < 2 {
							sessionCtx.Terminal.WriteErrorLine("사용법: /model <이름>")
						} else {
							slashApplyModel(parts[1], runtime)
							agent.Config.Model = parts[1]
							sessionCtx.Terminal.WriteErrorLine(fmt.Sprintf("모델이 '%s'로 전환됐습니다.", parts[1]))
						}
					case "/profile":
						if len(parts) < 2 {
							sessionCtx.Terminal.WriteErrorLine("사용법: /profile <이름>")
						} else if err := slashApplyProfile(parts[1], runtime); err != nil {
							sessionCtx.Terminal.WriteErrorLine(err.Error())
						} else {
							agent.Config = runtime.Config
							sessionCtx.Terminal.WriteErrorLine(fmt.Sprintf("프로파일이 '%s'로 전환됐습니다.", parts[1]))
						}
					default:
						sessionCtx.Terminal.WriteErrorLine(fmt.Sprintf("알 수 없는 명령어: %s  /help 로 도움말 확인", parts[0]))
					}
					continue
				}

				if err := runAgentStep(cmd, agent, sessionCtx.Terminal, sessionCtx.Store, sessionCtx.Record, input, runtime, dryRun); err != nil {
					sessionCtx.Terminal.WriteErrorLine("에러: " + err.Error())
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&sessionID, "session", "", "이어갈 세션 ID")
	cmd.Flags().BoolVar(&forkSession, "fork-session", false, "기존 세션을 복제해 새 세션으로 실행")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "도구를 실행하지 않고 계획만 출력합니다")
	cmd.Flags().StringVar(&format, "format", "", "최종 응답 형식 지정 (예: json)")
	cmd.Flags().StringVar(&schemaPath, "schema", "", "최종 응답 형식을 강제할 JSON Schema 파일 경로")
	return cmd
}

func runAgentStep(cmd *cobra.Command, agent *orchestrator.Agent, terminal *ui.Terminal, store *session.Store, record *session.Record, userPrompt string, runtime *app.Runtime, dryRun bool) error {
	appendMessage(store, record, "user", "", userPrompt, nil)

	totalTimeout := runtime.Config.Timeout() * time.Duration(runtime.Config.MaxSteps+2)
	ctx, cancel := context.WithTimeout(cmd.Context(), totalTimeout)
	defer cancel()

	terminal.StartStatus("에이전트 실행 중")
	defer terminal.StopStatus()

	var streamed, thinkingStarted bool
	runResult, err := agent.RunDetailedWithHooks(ctx, userPrompt, orchestrator.RunHooks{
		OnStatus: func(status string) {
			terminal.UpdateStatus(status)
		},
		OnThinkingChunk: func(chunk string) error {
			if !thinkingStarted {
				thinkingStarted = true
				terminal.StopStatus()
				if err := terminal.WriteThinkingHeader(); err != nil {
					return err
				}
			}
			return terminal.WriteThinking(chunk)
		},
		OnFinalChunk: func(chunk string) error {
			if !streamed {
				if thinkingStarted {
					_ = terminal.WriteThinkingEnd()
				}
				terminal.StopStatus()
			}
			streamed = true
			return terminal.WriteOutput(chunk)
		},
		OnToolApproval: func(tool string, args map[string]any) (bool, error) {
			if dryRun {
				argsJSON, _ := json.Marshal(args)
				fmt.Fprintf(cmd.ErrOrStderr(), "[dry-run] 도구: %-20s %s\n", tool, argsJSON)
				return false, nil
			}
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

	if runResult.Truncated {
		terminal.WriteErrorLine("경고: 응답이 컨텍스트 한도로 잘렸습니다 (더 큰 모델 또는 --model 옵션 권장)")
	}

	if runtime.ShowTrace {
		if err := writeTraceSummary(cmd.ErrOrStderr(), runResult.Traces); err != nil {
			return err
		}
	}

	if err := writeUsageStats(cmd.ErrOrStderr(), runResult.Usage, runtime.Config.ContextCharBudget, true); err != nil {
		return err
	}

	return nil
}
