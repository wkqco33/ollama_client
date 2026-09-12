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
)

const genSystemPrompt = `You are a shell command generator. The user will describe what they want to accomplish.
Output ONLY the shell command — no explanation, no markdown code fences, no commentary.
If multiple commands are needed, output them on separate lines using semicolons or pipes as appropriate.
Output nothing except the exact commands to run.`

// genExecRunner는 gen --exec가 생성된 명령을 실행할 때 쓰는 실행기다.
// 테스트에서 페이크로 교체할 수 있도록 함수 값으로 분리했다.
var genExecRunner = exec.CommandContext

func newGenCmd() *wcli.Command {
	var shell string
	var execFlag bool

	cmd := &wcli.Command{
		Use:   "gen <description>",
		Short: "자연어 설명으로 셸 명령어를 생성합니다",
		Long: `사용 예:
  ollama-client gen "find all Go files modified in the last 24 hours"
  ollama-client gen "list the 5 largest files in current directory"
  ollama-client gen --exec "show disk usage grouped by top-level directory"`,
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) < 1 {
				return apperrors.New(apperrors.KindUsage, "cmd.gen", "생성할 명령어 설명을 입력하세요 (예: gen \"find large files\")", nil)
			}

			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.gen"); err != nil {
				return err
			}

			description := strings.TrimSpace(strings.Join(ctx.Args, " "))

			var extraCtx string
			if isPiped(os.Stdin) {
				data, err := io.ReadAll(os.Stdin)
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
			terminal := newTerminal(ctx, runtime, !runtime.Config.Debug)

			ctxTimeout, cancel := context.WithTimeout(ctx.Context, runtime.Config.Timeout())
			defer cancel()

			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, genSystemPrompt)
			content, _, err := generateText(ctxTimeout, client, terminal, runtime.Config.Model, sysPrompt, userMsg, "명령어 생성 중")
			if err != nil {
				return err
			}

			generated := stripCodeFence(strings.TrimSpace(content))

			fmt.Fprintln(outWriter(ctx), generated)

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

			// gen --exec는 모델이 생성한 셸 명령을 실행하는 명시적 옵트인 기능이다.
			// --exec 없이는 실행되지 않고, 실행 전에 항상 사용자 확인(또는 --yes)을 거친다.
			execCmd := genExecRunner(ctxTimeout, shell, "-c", generated)
			execCmd.Stdout = outWriter(ctx)
			execCmd.Stderr = errWriter(ctx)
			return execCmd.Run()
		},
	}

	cmd.Flags().StringVar(&shell, "shell", "", "bash", "실행할 셸")
	cmd.Flags().BoolVar(&execFlag, "exec", "", false, "생성된 명령어를 즉시 실행합니다 (확인 후)")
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
