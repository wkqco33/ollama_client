package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ui"
)

func getCommitSystemPrompt(lang string) string {
	var langName string
	var examples string

	switch strings.ToLower(lang) {
	case "en", "english":
		langName = "English"
		examples = `"Add user authentication", "Fix null pointer in parser"`
	case "ko", "korean", "":
		langName = "Korean"
		examples = `"사용자 인증 추가", "파서의 널 포인터 에러 수정"`
	default:
		langName = lang
		examples = ""
	}

	prompt := fmt.Sprintf(`You are a git commit message generator. Given a git diff, write a concise commit message in %s.
Rules:
- Write the commit message in %s.`, langName, langName)

	if examples != "" {
		prompt += fmt.Sprintf(`
- First line: concise summary, max 72 characters (e.g., %s)`, examples)
	} else {
		prompt += `
- First line: concise summary, max 72 characters`
	}

	prompt += `
- No period at the end of the first line
- If more context is needed, add a blank line followed by a short body (2-3 lines max)
- Output ONLY the commit message, nothing else — no markdown, no explanation`

	return prompt
}

func newCommitCmd() *wcli.Command {
	var doCommit bool
	var lang string

	cmd := &wcli.Command{
		Use:   "commit",
		Short: "git diff를 분석해 커밋 메시지를 생성합니다",
		Long: `사용 예:
  ollama-client commit               # git diff --staged 자동 실행
  git diff HEAD~1 | ollama-client commit   # 파이프로 diff 전달
  ollama-client commit --commit      # 생성된 메시지로 git commit 실행`,
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) != 0 {
				return apperrors.New(apperrors.KindUsage, "cmd.commit", "commit 명령어는 인자를 받지 않습니다", nil)
			}

			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.commit"); err != nil {
				return err
			}

			terminal := ui.NewTerminal(outWriter(ctx), errWriter(ctx), !runtime.Config.Debug)

			var diff string
			if isPiped(os.Stdin) {
				data, err := io.ReadAll(os.Stdin)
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

			ctxTimeout, cancel := context.WithTimeout(ctx.Context, runtime.Config.Timeout())
			defer cancel()

			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, getCommitSystemPrompt(lang))
			content, _, err := generateText(ctxTimeout, client, terminal, runtime.Config.Model, sysPrompt, diff, "커밋 메시지 생성 중")
			if err != nil {
				return err
			}

			message := stripCodeFence(strings.TrimSpace(content))

			fmt.Fprintln(outWriter(ctx), message)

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
			commitCmd.Stdout = outWriter(ctx)
			commitCmd.Stderr = errWriter(ctx)
			return commitCmd.Run()
		},
	}

	cmd.Flags().BoolVar(&doCommit, "commit", "", false, "생성된 메시지로 git commit을 실행합니다 (확인 후)")
	cmd.Flags().StringVar(&lang, "lang", "l", "ko", "커밋 메시지 언어 (ko, en 등)")
	return cmd
}
