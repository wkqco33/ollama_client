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

const commitSystemPrompt = `You are a git commit message generator. Given a git diff, write a concise commit message.
Rules:
- First line: imperative mood, max 72 characters (e.g., "Add user authentication", "Fix null pointer in parser")
- No period at the end of the first line
- If more context is needed, add a blank line followed by a short body (2-3 lines max)
- Output ONLY the commit message, nothing else — no markdown, no explanation`

func newCommitCmd() *cobra.Command {
	var doCommit bool

	cmd := &cobra.Command{
		Use:   "commit",
		Short: "git diff를 분석해 커밋 메시지를 생성합니다",
		Example: `  ollama-client commit               # git diff --staged 자동 실행
  git diff HEAD~1 | ollama-client commit   # 파이프로 diff 전달
  ollama-client commit --commit      # 생성된 메시지로 git commit 실행`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.commit"); err != nil {
				return err
			}

			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			var diff string
			if isPiped(cmd.InOrStdin()) {
				data, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.commit", "stdin을 읽지 못했습니다", err)
				}
				diff = strings.TrimSpace(string(data))
			} else {
				out, err := exec.Command("git", "diff", "--staged").Output()
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.commit", "git diff --staged 실행에 실패했습니다", err)
				}
				diff = strings.TrimSpace(string(out))
			}

			if diff == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.commit", "스테이징된 변경사항이 없습니다. git add 후 다시 시도하세요", nil)
			}

			client := newOllamaClient(runtime)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("커밋 메시지 생성 중")

			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, commitSystemPrompt)
			resp, err := client.Chat(ctx, ollama.ChatRequest{
				Model: runtime.Config.Model,
				Messages: []ollama.Message{
					{Role: "system", Content: sysPrompt},
					{Role: "user", Content: diff},
				},
				Stream: false,
			})
			terminal.StopStatus()
			if err != nil {
				return err
			}

			message := strings.TrimSpace(resp.Message.Content)
			message = stripCodeFence(message)

			fmt.Fprintln(cmd.OutOrStdout(), message)

			if !doCommit {
				return nil
			}

			ok, err := terminal.Confirm(fmt.Sprintf("이 메시지로 커밋하시겠습니까?\n  %s", strings.ReplaceAll(message, "\n", "\n  ")))
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			commitCmd := exec.Command("git", "commit", "-m", message)
			commitCmd.Stdout = cmd.OutOrStdout()
			commitCmd.Stderr = cmd.ErrOrStderr()
			return commitCmd.Run()
		},
	}

	cmd.Flags().BoolVar(&doCommit, "commit", false, "생성된 메시지로 git commit을 실행합니다 (확인 후)")
	return cmd
}
