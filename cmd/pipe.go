package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/media"
	"ollama_client/internal/ollama"
	"ollama_client/internal/ui"
)

const defaultPipeSystemPrompt = `You are a text processing tool. Process the input text according to the instruction. Output only the processed result — no explanations, no preamble, no markdown unless the instruction explicitly asks for it.`

// composeInput은 입력 본문과 instruction을 user 메시지로 합친다.
// instruction이 비어 있으면(프리셋만으로 의도가 정해진 경우) Instruction 줄을 생략한다.
func composeInput(label, body, instruction string) string {
	if instruction == "" {
		return fmt.Sprintf("%s:\n%s", label, body)
	}
	return fmt.Sprintf("%s:\n%s\n\nInstruction: %s", label, body, instruction)
}

// buildFileMessage는 파일 종류를 감지해 user 메시지를 구성한다.
// PDF→텍스트 추출, 이미지→base64 멀티모달, 그 외→텍스트로 처리한다.
func buildFileMessage(ctx context.Context, terminal *ui.Terminal, filePath, instruction string) (ollama.Message, error) {
	switch media.DetectFileKind(filePath) {
	case "pdf":
		terminal.StartStatus("PDF 텍스트 추출 중")
		text, err := media.ExtractPDFText(ctx, filePath)
		terminal.StopStatus()
		if err != nil {
			return ollama.Message{}, apperrors.New(apperrors.KindIO, "cmd.media", err.Error(), err)
		}
		return ollama.Message{Role: "user", Content: composeInput("Document", text, instruction)}, nil
	case "image":
		b64, err := media.EncodeImageBase64(filePath)
		if err != nil {
			return ollama.Message{}, apperrors.New(apperrors.KindIO, "cmd.media", err.Error(), err)
		}
		return ollama.Message{Role: "user", Content: instruction, Images: []string{b64}}, nil
	default:
		data, err := os.ReadFile(filePath)
		if err != nil {
			return ollama.Message{}, apperrors.New(apperrors.KindIO, "cmd.media", "파일을 읽지 못했습니다", err)
		}
		return ollama.Message{Role: "user", Content: composeInput("Text", strings.TrimSpace(string(data)), instruction)}, nil
	}
}

func newPipeCmd() *cobra.Command {
	var systemPrompt string
	var preset string
	var filePath string
	var format string
	var schemaPath string

	cmd := &cobra.Command{
		Use:   "pipe [instruction]",
		Short: "stdin 텍스트를 LLM으로 변환해 stdout으로 출력합니다",
		Example: `  cat data.txt | ollama-client pipe "Extract timestamps to JSON"
  journalctl | tail -50 | ollama-client pipe "Find the root cause of this failure"
  ollama-client pipe --file report.pdf "이 문서를 요약해줘"
  cat main.go | ollama-client pipe --preset explain      # 코드 설명 (내장 프리셋)
  git diff | ollama-client pipe --preset review "focus on security"`,
		Args: func(cmd *cobra.Command, args []string) error {
			// instruction은 보통 필수지만, --preset/--system/--file 중 하나가 있으면 생략 가능
			if len(args) >= 1 || preset != "" || systemPrompt != "" || filePath != "" {
				return nil
			}
			return apperrors.New(apperrors.KindUsage, "cmd.pipe",
				"instruction을 입력하거나 --preset/--system/--file 중 하나를 지정하세요", nil)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.pipe"); err != nil {
				return err
			}

			if filePath == "" && !isPiped(cmd.InOrStdin()) {
				return apperrors.New(apperrors.KindUsage, "cmd.pipe",
					"stdin에 데이터가 없습니다. 파이프로 텍스트를 전달하거나 --file 플래그로 파일을 지정하세요", nil)
			}

			formatVal, err := parseFormatFlags(format, schemaPath)
			if err != nil {
				return err
			}

			instruction := strings.TrimSpace(strings.Join(args, " "))

			var sysPrompt string
			switch {
			case systemPrompt != "":
				sysPrompt = systemPrompt
			case preset != "":
				p, ok := resolvePreset(runtime.Config, preset)
				if !ok {
					return apperrors.New(apperrors.KindUsage, "cmd.pipe",
						fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다. 'preset list'로 사용 가능한 프리셋(내장 포함)을 확인하세요", preset), nil)
				}
				sysPrompt = prependAgentMD(runtime.AgentSystemPrompt, p)
			default:
				sysPrompt = prependAgentMD(runtime.AgentSystemPrompt, defaultPipeSystemPrompt)
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)

			ctx, cancel := context.WithTimeout(cmd.Context(), runtime.Config.Timeout())
			defer cancel()

			// 파일 종류에 따라 user 메시지 구성
			var userMsg ollama.Message
			if filePath != "" {
				userMsg, err = buildFileMessage(ctx, terminal, filePath, instruction)
				if err != nil {
					return err
				}
			} else {
				inputData, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.pipe", "stdin을 읽지 못했습니다", err)
				}
				inputText := strings.TrimSpace(string(inputData))
				if inputText == "" {
					return apperrors.New(apperrors.KindUsage, "cmd.pipe", "stdin이 비어 있습니다", nil)
				}
				userMsg = ollama.Message{Role: "user", Content: composeInput("Text", inputText, instruction)}
			}

			terminal.StartStatus("처리 중")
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
	cmd.Flags().StringVar(&filePath, "file", "", "처리할 파일 경로 (PDF, 이미지, 텍스트)")
	cmd.Flags().StringVar(&format, "format", "", "응답 형식 지정 (예: json)")
	cmd.Flags().StringVar(&schemaPath, "schema", "", "응답 형식을 강제할 JSON Schema 파일 경로")
	return cmd
}
