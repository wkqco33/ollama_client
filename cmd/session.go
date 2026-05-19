package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/benchmark"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/session"
	"ollama_client/internal/ui"
)

func newSessionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "session",
		Short: "세션 기록을 조회합니다",
	}
	cmd.AddCommand(newSessionListCmd())
	cmd.AddCommand(newSessionShowCmd())
	cmd.AddCommand(newSessionForkCmd())
	cmd.AddCommand(newSessionReplayCmd())
	cmd.AddCommand(newSessionExportBenchmarkCmd())
	return cmd
}

func newSessionListCmd() *cobra.Command {
	var limit int
	var interactive bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "최근 세션 목록을 출력합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			items, err := store.List(limit)
			if err != nil {
				return err
			}

			if !interactive {
				payload, err := json.MarshalIndent(items, "", "  ")
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
				return err
			}

			// 인터랙티브 모드
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), false)
			displayItems := make([]string, len(items))
			for i, item := range items {
				displayItems[i] = fmt.Sprintf("[%s] %s (%s)", item.ID[:8], item.Command, item.UpdatedAt.Format("2006-01-02 15:04:05"))
			}

			idx, err := terminal.SelectFromList("최근 세션 목록", displayItems)
			if err != nil {
				return err
			}

			selected := items[idx]
			record, err := store.Load(selected.ID)
			if err != nil {
				return err
			}

			payload, err := json.MarshalIndent(record, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "출력할 세션 수")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "인터랙티브 모드로 세션 선택")
	return cmd
}

func newSessionShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show [id]",
		Short: "세션 상세 내용을 출력합니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			record, err := store.Load(args[0])
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(record, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
			return err
		},
	}
}

func newSessionForkCmd() *cobra.Command {
	var command string
	var model string

	cmd := &cobra.Command{
		Use:   "fork [id]",
		Short: "기존 세션을 복제해 새 세션을 만듭니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if command == "" {
				command = "run"
			}
			if model == "" {
				model = runtime.Config.Model
			}
			store := session.NewStore(runtime.Config.SessionDir)
			record, err := store.Load(args[0])
			if err != nil {
				return err
			}
			forked, err := store.Fork(record, command, model, runtime.WorkDir, runtime.TraceID)
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(forked, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
			return err
		},
	}
	cmd.Flags().StringVar(&command, "command", "", "새 세션의 명령 이름")
	cmd.Flags().StringVar(&model, "model", "", "새 세션의 모델 이름")
	return cmd
}

func newSessionReplayCmd() *cobra.Command {
	var fromStep int

	cmd := &cobra.Command{
		Use:   "replay [id]",
		Short: "저장된 세션 trace를 재생합니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			record, err := store.Load(args[0])
			if err != nil {
				return err
			}
			traces := collectTraces(record)
			for _, trace := range traces {
				if trace.Step < fromStep {
					continue
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "step=%d kind=%s tool=%s reason=%s\n%s\n\n", trace.Step, trace.Kind, trace.Tool, trace.Reason, trace.Content); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&fromStep, "from-step", 0, "이 step부터 출력합니다")
	return cmd
}

func newSessionExportBenchmarkCmd() *cobra.Command {
	var name string
	var expects []string

	cmd := &cobra.Command{
		Use:   "export-benchmark [id] [path]",
		Short: "세션을 벤치마크 케이스로 내보냅니다",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			record, err := store.Load(args[0])
			if err != nil {
				return err
			}
			promptText := lastPrompt(record)
			if promptText == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.sessionExportBenchmark", "내보낼 사용자 프롬프트를 찾지 못했습니다", nil)
			}
			if name == "" {
				name = "session-" + record.ID
			}
			suite := benchmark.Suite{
				Name: "exported-session",
				Cases: []benchmark.Case{{
					Name:           name,
					Prompt:         promptText,
					ExpectContains: expects,
				}},
			}
			payload, err := json.MarshalIndent(suite, "", "  ")
			if err != nil {
				return err
			}
			return os.WriteFile(args[1], append(payload, '\n'), 0o644)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "벤치마크 케이스 이름")
	cmd.Flags().StringArrayVar(&expects, "expect", nil, "기대 문자열")
	return cmd
}

func collectTraces(record session.Record) []orchestrator.Trace {
	out := make([]orchestrator.Trace, 0)
	for _, msg := range record.Messages {
		raw, ok := msg.Meta["traces"]
		if !ok {
			continue
		}
		payload, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		var traces []orchestrator.Trace
		if err := json.Unmarshal(payload, &traces); err != nil {
			continue
		}
		out = append(out, traces...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Step == out[j].Step {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Step < out[j].Step
	})
	return out
}

func lastPrompt(record session.Record) string {
	for i := len(record.Messages) - 1; i >= 0; i-- {
		if strings.EqualFold(record.Messages[i].Role, "user") {
			return record.Messages[i].Content
		}
	}
	return ""
}
