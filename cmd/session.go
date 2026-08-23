package cmd

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/session"
	"ollama_client/internal/ui"
)

func newSessionCmd() *wcli.Command {
	cmd := &wcli.Command{
		Use:   "session",
		Short: "세션 기록을 조회합니다",
	}
	cmd.AddCommand(newSessionListCmd())
	cmd.AddCommand(newSessionShowCmd())
	cmd.AddCommand(newSessionForkCmd())
	cmd.AddCommand(newSessionReplayCmd())
	return cmd
}

func newSessionListCmd() *wcli.Command {
	var limit int
	var interactive bool
	cmd := &wcli.Command{
		Use:   "list",
		Short: "최근 세션 목록을 출력합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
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
				_, err = fmt.Fprintln(outWriter(ctx), string(payload))
				return err
			}

			// 인터랙티브 모드
			terminal := ui.NewTerminal(outWriter(ctx), errWriter(ctx), false)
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
			_, err = fmt.Fprintln(outWriter(ctx), string(payload))
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", "", 20, "출력할 세션 수")
	cmd.Flags().BoolVar(&interactive, "interactive", "i", false, "인터랙티브 모드로 세션 선택")
	return cmd
}

func newSessionShowCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "show [id]",
		Short: "세션 상세 내용을 출력합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireExactArgs(ctx, 1, "조회할 세션 ID를 지정하세요 (예: session show <id>)"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			record, err := store.Load(ctx.Args[0])
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(record, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(outWriter(ctx), string(payload))
			return err
		},
	}
}

func newSessionForkCmd() *wcli.Command {
	var command string
	var model string

	cmd := &wcli.Command{
		Use:   "fork [id]",
		Short: "기존 세션을 복제해 새 세션을 만듭니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireExactArgs(ctx, 1, "복제할 세션 ID를 지정하세요 (예: session fork <id>)"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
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
			record, err := store.Load(ctx.Args[0])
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
			_, err = fmt.Fprintln(outWriter(ctx), string(payload))
			return err
		},
	}
	cmd.Flags().StringVar(&command, "command", "", "", "새 세션의 명령 이름")
	cmd.Flags().StringVar(&model, "model", "", "", "새 세션의 모델 이름")
	return cmd
}

func newSessionReplayCmd() *wcli.Command {
	var fromStep int

	cmd := &wcli.Command{
		Use:   "replay [id]",
		Short: "저장된 세션 trace를 재생합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireExactArgs(ctx, 1, "재생할 세션 ID를 지정하세요 (예: session replay <id>)"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			record, err := store.Load(ctx.Args[0])
			if err != nil {
				return err
			}
			traces := collectTraces(record)
			for _, trace := range traces {
				if trace.Step < fromStep {
					continue
				}
				if _, err := fmt.Fprintf(outWriter(ctx), "step=%d kind=%s tool=%s reason=%s\n%s\n\n", trace.Step, trace.Kind, trace.Tool, trace.Reason, trace.Content); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&fromStep, "from-step", "", 0, "이 step부터 출력합니다")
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
