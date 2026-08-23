package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/ui"
)

func newBatchCmd() *wcli.Command {
	var jsonMode bool
	var pipeInstruction string
	var separator string

	cmd := &wcli.Command{
		Use:   "batch <file>",
		Short: "파일의 여러 프롬프트를 순서대로 실행합니다",
		Long: `사용 예:
  ollama-client batch prompts.txt               # 한 줄 = 한 프롬프트
  ollama-client batch --json queries.json        # JSON 문자열 배열
  ollama-client batch --pipe-each "JSON으로 변환해" data.txt  # 각 줄을 pipe처럼 처리`,
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) != 1 {
				return apperrors.New(apperrors.KindUsage, "cmd.batch", "프롬프트 파일 경로를 지정하세요 (예: batch prompts.txt)", nil)
			}

			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.batch"); err != nil {
				return err
			}

			prompts, err := loadBatchPrompts(ctx.Args[0], jsonMode)
			if err != nil {
				return err
			}
			if len(prompts) == 0 {
				return apperrors.New(apperrors.KindUsage, "cmd.batch", "실행할 프롬프트가 없습니다", nil)
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(outWriter(ctx), errWriter(ctx), !runtime.Config.Debug)

			isPipeMode := pipeInstruction != ""
			var sysPrompt string
			if isPipeMode {
				sysPrompt = prependAgentMD(runtime.AgentSystemPrompt, defaultPipeSystemPrompt)
			}

			for i, prompt := range prompts {
				if i > 0 {
					fmt.Fprintln(outWriter(ctx), separator)
				}

				var userMsg string
				if isPipeMode {
					userMsg = fmt.Sprintf("Text:\n%s\n\nInstruction: %s", prompt, pipeInstruction)
				} else {
					userMsg = prompt
				}

				terminal.StartStatus(fmt.Sprintf("[%d/%d] 처리 중", i+1, len(prompts)))

				ctxTimeout, cancel := context.WithTimeout(ctx.Context, runtime.Config.Timeout())

				messages := []ollama.Message{}
				if sysPrompt != "" {
					messages = append(messages, ollama.Message{Role: "system", Content: sysPrompt})
				}
				messages = append(messages, ollama.Message{Role: "user", Content: userMsg})

				_, _, err = streamChat(ctxTimeout, client, terminal, outWriter(ctx), ollama.ChatRequest{
					Model:    runtime.Config.Model,
					Messages: messages,
					Stream:   true,
				})
				cancel()

				if err != nil {
					terminal.StopStatus()
					terminal.WriteErrorLine(fmt.Sprintf("[%d/%d] 오류: %s", i+1, len(prompts), err.Error()))
					continue
				}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&jsonMode, "json", "", false, "입력 파일을 JSON 문자열 배열로 파싱합니다")
	cmd.Flags().StringVar(&pipeInstruction, "pipe-each", "", "", "각 줄을 pipe 명령처럼 처리할 때 사용할 instruction")
	cmd.Flags().StringVar(&separator, "sep", "", "---", "각 응답 사이에 출력할 구분자")
	return cmd
}

func loadBatchPrompts(path string, jsonMode bool) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, apperrors.New(apperrors.KindIO, "cmd.batch", "파일을 읽지 못했습니다", err)
	}

	if jsonMode {
		var items []string
		if err := json.Unmarshal(data, &items); err != nil {
			return nil, apperrors.New(apperrors.KindUsage, "cmd.batch", "JSON 파싱에 실패했습니다. 문자열 배열 형식이어야 합니다", err)
		}
		var result []string
		for _, s := range items {
			if t := strings.TrimSpace(s); t != "" {
				result = append(result, t)
			}
		}
		return result, nil
	}

	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines, nil
}
