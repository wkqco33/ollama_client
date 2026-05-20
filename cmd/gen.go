package cmd

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/ui"
)

const genSystemPrompt = `You are a shell command generator. The user will describe what they want to accomplish.
Output ONLY the shell command — no explanation, no markdown code fences, no commentary.
If multiple commands are needed, output them on separate lines using semicolons or pipes as appropriate.
Output nothing except the exact commands to run.`

func newGenCmd() *cobra.Command {
	var shell string
	var execFlag bool

	cmd := &cobra.Command{
		Use:   "gen <description>",
		Short: "자연어 설명으로 셸 명령어를 생성합니다",
		Example: `  ollama-client gen "find all Go files modified in the last 24 hours"
  ollama-client gen "list the 5 largest files in current directory"
  ollama-client gen --exec "show disk usage grouped by top-level directory"`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.gen"); err != nil {
				return err
			}

			description := strings.TrimSpace(strings.Join(args, " "))

			var extraCtx string
			if isPiped(cmd.InOrStdin()) {
				data, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.gen", "stdin을 읽지 못했습니다", err)
				}
				extraCtx = strings.TrimSpace(string(data))
			}

			userMsg := description
			if extraCtx != "" {
				userMsg = fmt.Sprintf("%s\n\nAdditional context:\n%s", description, extraCtx)
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("명령어 생성 중")

			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, genSystemPrompt)
			resp, err := client.Chat(ctx, ollama.ChatRequest{
				Model: runtime.Config.Model,
				Messages: []ollama.Message{
					{Role: "system", Content: sysPrompt},
					{Role: "user", Content: userMsg},
				},
				Stream: false,
			})
			terminal.StopStatus()
			if err != nil {
				return err
			}

			generated := strings.TrimSpace(resp.Message.Content)
			generated = stripCodeFence(generated)

			fmt.Fprintln(cmd.OutOrStdout(), generated)

			if !execFlag {
				return nil
			}

			ok, err := terminal.Confirm(fmt.Sprintf("실행하시겠습니까?\n  %s", strings.ReplaceAll(generated, "\n", "\n  ")))
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			execCmd := exec.CommandContext(ctx, shell, "-c", generated)
			execCmd.Stdout = cmd.OutOrStdout()
			execCmd.Stderr = cmd.ErrOrStderr()
			return execCmd.Run()
		},
	}

	cmd.Flags().StringVar(&shell, "shell", "bash", "실행할 셸")
	cmd.Flags().BoolVar(&execFlag, "exec", false, "생성된 명령어를 즉시 실행합니다 (확인 후)")
	return cmd
}

func stripCodeFence(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) < 2 {
		return s
	}
	first := strings.TrimSpace(lines[0])
	last := strings.TrimSpace(lines[len(lines)-1])
	if strings.HasPrefix(first, "```") && last == "```" {
		return strings.Join(lines[1:len(lines)-1], "\n")
	}
	return s
}
