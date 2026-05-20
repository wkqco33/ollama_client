package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/ui"
)

const rewriteSystemPrompt = `You are a code/text transformation tool. Transform the provided content according to the instruction.
Output ONLY the transformed content — no explanations, no markdown code fences, no preamble, no commentary.
The output will be written directly to the file, so it must be complete and correct.`

func newRewriteCmd() *cobra.Command {
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "rewrite <file> <instruction>",
		Short: "파일 내용을 LLM으로 변환해 덮어씁니다",
		Example: `  ollama-client rewrite main.go "변수명을 스네이크 케이스로 변환해"
  ollama-client rewrite config.json "모든 값을 빈 문자열로 초기화해"
  ollama-client rewrite --dry-run main.go "포맷 정리해"`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.rewrite"); err != nil {
				return err
			}

			filePath := args[0]
			instruction := strings.TrimSpace(strings.Join(args[1:], " "))

			data, err := os.ReadFile(filePath)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.rewrite", "파일을 읽지 못했습니다", err)
			}
			original := string(data)

			userMsg := fmt.Sprintf("File: %s\n\nContent:\n%s\n\nInstruction: %s", filePath, original, instruction)

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("변환 중")

			sysPrompt := prependAgentMD(runtime.AgentSystemPrompt, rewriteSystemPrompt)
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

			if resp.DoneReason == "length" {
				terminal.WriteErrorLine("경고: 응답이 컨텍스트 한도로 잘렸습니다. 파일이 너무 크거나 모델 컨텍스트를 늘려야 할 수 있습니다.")
				return apperrors.New(apperrors.KindUsage, "cmd.rewrite", "응답이 잘려 파일에 쓰지 않았습니다", nil)
			}

			result := resp.Message.Content
			result = stripCodeFence(result)

			if dryRun {
				fmt.Fprint(cmd.OutOrStdout(), result)
				if !strings.HasSuffix(result, "\n") {
					fmt.Fprintln(cmd.OutOrStdout())
				}
				return nil
			}

			ok, err := terminal.Confirm(fmt.Sprintf("'%s' 파일을 덮어쓰시겠습니까?", filePath))
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			if err := os.WriteFile(filePath, []byte(result), 0o644); err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.rewrite", "파일을 저장하지 못했습니다", err)
			}

			terminal.WriteErrorLine(fmt.Sprintf("'%s' 저장 완료", filePath))
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "파일을 덮어쓰지 않고 변환 결과만 stdout으로 출력합니다")
	return cmd
}
