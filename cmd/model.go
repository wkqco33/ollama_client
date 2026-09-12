package cmd

import (
	"fmt"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
)

func newModelCmd(registry *commandRegistry, path string) *wcli.Command {
	cmd := &wcli.Command{
		Use:   "model",
		Short: "Ollama 모델을 관리합니다",
	}
	registry.register(cmd, path,
		newModelListCmd(),
		newModelBenchmarkCmd(),
	)
	return cmd
}

func newModelListCmd() *wcli.Command {
	var jsonOut bool

	cmd := &wcli.Command{
		Use:   "list",
		Short: "설치된 Ollama 모델 목록을 출력합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			client := newOllamaClient(runtime)
			models, err := client.ListModels(ctx.Context)
			if err != nil {
				return err
			}

			if jsonOut {
				return writeJSON(outWriter(ctx), models)
			}

			if len(models) == 0 {
				_, err = fmt.Fprintln(outWriter(ctx), "설치된 모델이 없습니다.")
				return err
			}
			w := outWriter(ctx)
			fmt.Fprintf(w, "%-40s %8s\n", "이름", "크기")
			fmt.Fprintf(w, "%-40s %8s\n", "----------------------------------------", "--------")
			for _, m := range models {
				fmt.Fprintf(w, "%-40s %8s\n", m.Name, formatBytes(m.Size))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", "", false, "기계 판독용 JSON으로 출력합니다")
	return cmd
}

func newModelBenchmarkCmd() *wcli.Command {
	cmd := &wcli.Command{
		Use:   "benchmark [model]",
		Short: "로컬 Ollama 모델의 추론 속도(TPS, TTFT)를 벤치마킹합니다",
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) > 1 {
				return apperrors.New(apperrors.KindUsage, "cmd.model.bench", "벤치마크할 모델은 최대 1개만 지정할 수 있습니다", nil)
			}

			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			client := newOllamaClient(runtime)

			// 모델 지정 처리
			targetModel := runtime.Config.Model
			if len(ctx.Args) > 0 {
				targetModel = ctx.Args[0]
			}
			if targetModel == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.model.bench",
					"벤치마크할 모델 이름이 지정되지 않았습니다. 설정 파일에 모델을 정의하거나 인자로 전달하세요", nil)
			}

			// 모델 생존 확인
			models, err := client.ListModels(ctx.Context)
			if err != nil {
				return apperrors.New(apperrors.KindModel, "cmd.model.bench", "Ollama 모델 목록을 가져오지 못했습니다", err)
			}
			found := false
			for _, m := range models {
				if m.Name == targetModel || strings.Split(m.Name, ":")[0] == targetModel {
					found = true
					break
				}
			}
			if !found {
				return apperrors.New(apperrors.KindModel, "cmd.model.bench",
					fmt.Sprintf("로컬 Ollama에 '%s' 모델이 존재하지 않습니다. 'ollama pull %s'를 먼저 수행하세요", targetModel, targetModel), nil)
			}

			prompts := []struct {
				name string
				text string
			}{
				{name: "단발성 짧은 질문 (Joke)", text: "Hello, tell me a 1-sentence joke."},
				{name: "적당한 추론 및 작문 (Recursion)", text: "Explain recursion in programming using a simple analogy. Keep it under 100 words."},
				{name: "코드 생성 능력 (File Reader)", text: "Write a Go function that reads a file line by line and counts occurrences of a target word. Do not output anything except code."},
			}

			w := outWriter(ctx)
			fmt.Fprintf(w, "▶ '%s' 모델 벤치마크를 시작합니다... (총 %d단계)\n\n", targetModel, len(prompts))

			var totalTps float64
			var countTps int

			for i, p := range prompts {
				fmt.Fprintf(w, "[%d/%d] %s\n", i+1, len(prompts), p.name)
				fmt.Fprintf(w, " - 질문: %q\n", p.text)

				req := ollama.ChatRequest{
					Model: targetModel,
					Messages: []ollama.Message{
						{Role: "user", Content: p.text},
					},
					Stream: false,
				}

				resp, err := client.Chat(ctx.Context, req)
				if err != nil {
					fmt.Fprintf(w, " ❌ 실행 실패: %v\n\n", err)
					continue
				}

				loadSec := float64(resp.LoadDuration) / 1e9
				promptEvalSec := float64(resp.PromptEvalDuration) / 1e9
				evalSec := float64(resp.EvalDuration) / 1e9
				totalSec := float64(resp.TotalDuration) / 1e9

				var promptSpeed float64
				if promptEvalSec > 0 {
					promptSpeed = float64(resp.PromptEvalCount) / promptEvalSec
				}
				var genSpeed float64
				if evalSec > 0 {
					genSpeed = float64(resp.EvalCount) / evalSec
					totalTps += genSpeed
					countTps++
				}

				ttft := loadSec + promptEvalSec

				fmt.Fprintf(w, "  ✓ 모델 로드 시간:   %.3fs\n", loadSec)
				fmt.Fprintf(w, "  ✓ 입력 토큰 평가:   %d tokens (속도: %.1f tokens/s)\n", resp.PromptEvalCount, promptSpeed)
				fmt.Fprintf(w, "  ✓ 출력 토큰 생성:   %d tokens (속도: %.1f tokens/s)\n", resp.EvalCount, genSpeed)
				fmt.Fprintf(w, "  ✓ 첫 토큰 지연(TTFT): %.3fs\n", ttft)
				fmt.Fprintf(w, "  ✓ 총 소요 시간:     %.3fs\n\n", totalSec)
			}

			if countTps > 0 {
				avgTps := totalTps / float64(countTps)
				fmt.Fprintf(w, "========================================\n")
				fmt.Fprintf(w, "📊 벤치마크 결과 요약 (%s)\n", targetModel)
				fmt.Fprintf(w, " - 평균 토큰 생성 속도(TPS): %.2f tokens/s\n", avgTps)
				fmt.Fprintf(w, "========================================\n")
			}

			return nil
		},
	}
	return cmd
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(b)/float64(1<<20))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
