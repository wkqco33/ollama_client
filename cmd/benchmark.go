package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/benchmark"
	"ollama_client/internal/config"
	"ollama_client/internal/mcp"
	"ollama_client/internal/memory"
	"ollama_client/internal/ollama"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/prompt"
	"ollama_client/internal/rag"
	"ollama_client/internal/session"
	"ollama_client/internal/tools"
)

func newBenchmarkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "benchmark",
		Short: "벤치마크와 리플레이를 실행합니다",
	}
	cmd.AddCommand(newBenchmarkInitCmd())
	cmd.AddCommand(newBenchmarkRunCmd())
	cmd.AddCommand(newBenchmarkCompareCmd())
	cmd.AddCommand(newBenchmarkGateCmd())
	cmd.AddCommand(newBenchmarkGenerateCmd())
	return cmd
}

func newBenchmarkGenerateCmd() *cobra.Command {
	var limit int
	return &cobra.Command{
		Use:   "generate [output-path]",
		Short: "최근 세션들로부터 벤치마크 케이스를 자동 생성합니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			store := session.NewStore(runtime.Config.SessionDir)
			items, err := store.List(limit)
			if err != nil {
				return err
			}

			suite := benchmark.Suite{
				Name:  "auto-generated-" + time.Now().Format("20060102"),
				Cases: make([]benchmark.Case, 0),
			}

			for _, item := range items {
				record, err := store.Load(item.ID)
				if err != nil {
					continue
				}
				promptText := lastPrompt(record)
				if promptText == "" || len(promptText) < 10 {
					continue
				}

				suite.Cases = append(suite.Cases, benchmark.Case{
					Name:   fmt.Sprintf("session-%s", item.ID[:8]),
					Prompt: promptText,
				})
			}

			payload, err := json.MarshalIndent(suite, "", "  ")
			if err != nil {
				return err
			}
			return os.WriteFile(args[0], append(payload, '\n'), 0o644)
		},
	}
}

func newBenchmarkInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init [path]",
		Short: "예제 벤치마크 파일을 생성합니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			suite := benchmark.Suite{
				Name: "default",
				Cases: []benchmark.Case{
					{Name: "readme-summary", Prompt: "README.md 읽고 요약해줘", ExpectContains: []string{"cli", "ollama"}},
					{Name: "project-structure", Prompt: "현재 프로젝트 구조를 요약해줘", ExpectContains: []string{"cmd", "internal"}},
				},
			}
			payload, err := json.MarshalIndent(suite, "", "  ")
			if err != nil {
				return err
			}
			return os.WriteFile(args[0], append(payload, '\n'), 0o644)
		},
	}
}

func newBenchmarkRunCmd() *cobra.Command {
	var filePath string
	var models []string

	cmd := &cobra.Command{
		Use:   "run",
		Short: "벤치마크 파일을 실행합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			if len(models) == 0 && strings.TrimSpace(runtime.Config.Model) == "" {
				return apperrors.New(apperrors.KindConfig, "cmd.benchmarkRun", "모델 이름이 비어 있습니다. --benchmark-model 또는 --model, config init으로 설정하세요", nil)
			}

			suite, err := benchmark.LoadSuite(filePath)
			if err != nil {
				return err
			}
			if len(models) == 0 {
				models = []string{runtime.Config.Model}
			}

			idx, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				return err
			}
			result := benchmark.Result{
				SuiteName: suite.Name,
				StartedAt: time.Now().UTC(),
				Results:   make([]benchmark.CaseResult, 0, len(suite.Cases)*len(models)),
			}

			for _, model := range models {
				for _, item := range suite.Cases {
					start := time.Now()
					modelCfg := withModel(runtime.Config, model)
					client := ollama.NewClient(modelCfg.Host, modelCfg.Timeout(), runtime.Logger)
					manager := mcp.NewManager(modelCfg, runtime.Logger)
					registry := tools.NewRegistry(tools.Builtin(modelCfg)...)
					for _, tool := range manager.ToolAdapters(cmd.Context()) {
						registry.Add(tool)
					}
					agent := orchestrator.Agent{
						Client:   client,
						Registry: registry,
						Memory:   memory.NewManager(modelCfg.ContextCharBudget),
						RAG:      idx,
						Config:   modelCfg,
						Logger:   runtime.Logger.With("benchmark_case", item.Name, "benchmark_model", model),
						WorkDir:  runtime.WorkDir,
						TraceID:  runtime.TraceID,
						Prompts:  prompt.Load(modelCfg),
					}
					ctx, cancel := context.WithTimeout(cmd.Context(), modelCfg.Timeout()*time.Duration(modelCfg.MaxSteps+2))
					runResult, runErr := agent.RunDetailed(ctx, item.Prompt)
					cancel()
					manager.Close()
					response := ""
					success := false
					missing := []string(nil)
					if runErr == nil {
						response = runResult.Message
						success, missing = benchmark.EvaluateContains(item.ExpectContains, response)
					}
					if runErr != nil {
						response = runErr.Error()
					}
					result.Results = append(result.Results, benchmark.CaseResult{
						Name:         item.Name,
						Model:        model,
						Prompt:       item.Prompt,
						Response:     response,
						DurationMS:   time.Since(start).Milliseconds(),
						Success:      runErr == nil && success,
						MissingTerms: missing,
					})
				}
			}
			result.FinishedAt = time.Now().UTC()
			path, err := benchmark.SaveResult(runtime.Config.BenchmarkDir, result)
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n", path, payload); err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&filePath, "file", "", "벤치마크 JSON 파일 경로")
	cmd.Flags().StringArrayVar(&models, "benchmark-model", nil, "반복 실행할 모델")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func withModel(cfg config.Config, model string) config.Config {
	cfg.Model = model
	return cfg
}

func newBenchmarkCompareCmd() *cobra.Command {
	var files []string

	cmd := &cobra.Command{
		Use:   "compare",
		Short: "여러 벤치마크 결과를 비교합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			report, err := benchmark.Compare(files)
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n", benchmark.FormatCompare(report), payload); err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&files, "file", nil, "비교할 벤치마크 결과 JSON 경로")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func newBenchmarkGateCmd() *cobra.Command {
	var files []string
	var baselines []string
	var minSuccessRate float64
	var maxAverageDurationMS int64
	var maxAverageDurationRatio float64
	var minSuccessRateRegression float64

	cmd := &cobra.Command{
		Use:   "gate",
		Short: "벤치마크 결과에 pass/fail 게이트를 적용합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			report, err := benchmark.Gate(files, baselines, benchmark.GateOptions{
				MinSuccessRate:           minSuccessRate,
				MaxAverageDurationMS:     maxAverageDurationMS,
				MaxAverageDurationRatio:  maxAverageDurationRatio,
				MinSuccessRateRegression: minSuccessRateRegression,
			})
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), string(payload)); err != nil {
				return err
			}
			if !report.Passed {
				return apperrors.New(apperrors.KindUsage, "cmd.benchmarkGate", "회귀 게이트 실패", nil)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&files, "file", nil, "검사할 벤치마크 결과 JSON 경로")
	cmd.Flags().StringArrayVar(&baselines, "baseline", nil, "비교 기준 벤치마크 결과 JSON 경로")
	cmd.Flags().Float64Var(&minSuccessRate, "min-success-rate", 0, "최소 허용 성공률(0~1)")
	cmd.Flags().Int64Var(&maxAverageDurationMS, "max-average-duration-ms", 0, "최대 허용 평균 지연(ms)")
	cmd.Flags().Float64Var(&maxAverageDurationRatio, "max-average-duration-ratio", 0, "baseline 대비 허용 평균 지연 배수")
	cmd.Flags().Float64Var(&minSuccessRateRegression, "min-success-rate-regression", 0, "baseline 대비 허용 성공률 하락 폭")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}
