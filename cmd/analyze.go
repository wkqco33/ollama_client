package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/ui"
)

const defaultAnalyzeSystemPrompt = `You are a document and image analyst. Read the provided document or image and analyze it. Summarize the key points clearly and answer the user's instruction in Korean unless asked otherwise. Be concise and factual.`

const defaultAnalyzeInstruction = "내용을 한국어로 요약하고 핵심을 분석해줘"

func newAnalyzeCmd() *cobra.Command {
	var systemPrompt string
	var preset string
	var format string
	var schemaPath string

	cmd := &cobra.Command{
		Use:   "analyze <file> [instruction]",
		Short: "이미지/PDF/텍스트 파일을 읽고 요약·분석합니다",
		Example: `  ollama-client analyze report.pdf                       # 기본: 요약 + 핵심 분석
  ollama-client analyze report.pdf "재무 위험만 짚어줘"
  ollama-client analyze chart.png "이 그래프가 보여주는 추세는?"
  ollama-client analyze report.pdf --format json --schema schema.json`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 {
				return apperrors.New(apperrors.KindUsage, "cmd.analyze",
					"분석할 파일 경로를 지정하세요 (예: analyze report.pdf)", nil)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.analyze"); err != nil {
				return err
			}

			formatVal, err := parseFormatFlags(format, schemaPath)
			if err != nil {
				return err
			}

			filePath := args[0]
			instruction := strings.TrimSpace(strings.Join(args[1:], " "))
			if instruction == "" {
				instruction = defaultAnalyzeInstruction
			}

			var sysPrompt string
			switch {
			case systemPrompt != "":
				sysPrompt = systemPrompt
			case preset != "":
				p, ok := resolvePreset(runtime.Config, preset)
				if !ok {
					return apperrors.New(apperrors.KindUsage, "cmd.analyze",
						fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다. 'preset list'로 사용 가능한 프리셋(내장 포함)을 확인하세요", preset), nil)
				}
				sysPrompt = prependAgentMD(runtime.AgentSystemPrompt, p)
			default:
				sysPrompt = prependAgentMD(runtime.AgentSystemPrompt, defaultAnalyzeSystemPrompt)
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			userMsg, err := buildFileMessage(ctx, terminal, filePath, instruction)
			if err != nil {
				return err
			}

			terminal.StartStatus("분석 중")
			defer terminal.StopStatus()

			usage, truncated, err := streamChat(ctx, client, terminal, cmd.OutOrStdout(), ollama.ChatRequest{
				Model: runtime.Config.Model,
				Messages: []ollama.Message{
					{Role: "system", Content: sysPrompt},
					userMsg,
				},
				Stream: true,
				Think:  runtime.Config.Think,
				Format: formatVal,
			})
			if err != nil {
				return err
			}
			if truncated {
				terminal.WriteErrorLine("경고: 응답이 컨텍스트 한도로 잘렸습니다")
			}

			return writeUsageStats(cmd.ErrOrStderr(), usage, runtime.Config.ContextCharBudget, false)
		},
	}

	cmd.Flags().StringVar(&systemPrompt, "system", "", "시스템 프롬프트 오버라이드")
	cmd.Flags().StringVar(&preset, "preset", "", "프리셋 이름을 시스템 프롬프트로 사용 (내장: explain, review)")
	cmd.Flags().StringVar(&format, "format", "", "응답 형식 지정 (예: json)")
	cmd.Flags().StringVar(&schemaPath, "schema", "", "응답 형식을 강제할 JSON Schema 파일 경로")
	return cmd
}
