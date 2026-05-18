package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/benchmark"
	"ollama_client/internal/config"
	"ollama_client/internal/modelprofile"
	"ollama_client/internal/prompt"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "설정 파일을 조회하거나 생성합니다",
	}

	cmd.AddCommand(newConfigInitCmd())
	cmd.AddCommand(newConfigShowCmd())
	cmd.AddCommand(newConfigProfileCmd())

	return cmd
}

func newConfigInitCmd() *cobra.Command {
	var force bool
	var withExamples bool

	cmd := &cobra.Command{
		Use:   "init",
		Short: "기본 설정 파일을 생성합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			if err := runtime.Config.Save(force); err != nil {
				return err
			}
			if withExamples {
				if err := writeExamples(runtime.Config); err != nil {
					return err
				}
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "설정 파일을 생성했습니다: %s\n", runtime.Config.Path)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configInit", "결과를 출력하지 못했습니다", err)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&force, "force", false, "기존 설정 파일을 덮어씁니다")
	cmd.Flags().BoolVar(&withExamples, "with-examples", false, "예제 프롬프트와 벤치마크 파일을 함께 생성합니다")
	return cmd
}

func newConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "현재 설정을 출력합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			payload, err := json.MarshalIndent(runtime.Config, "", "  ")
			if err != nil {
				return apperrors.New(apperrors.KindInternal, "cmd.configShow", "설정을 직렬화하지 못했습니다", err)
			}

			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "path: %s\n%s\n", runtime.Config.Path, payload); err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configShow", "결과를 출력하지 못했습니다", err)
			}

			return nil
		},
	}
}

func newConfigProfileCmd() *cobra.Command {
	var model string

	cmd := &cobra.Command{
		Use:   "profile",
		Short: "모델 프로파일 적용 결과를 출력합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := runtime.Config
			if model != "" {
				cfg.Model = model
			}
			applied, profile := modelprofile.Apply(cfg)
			payload, err := json.MarshalIndent(map[string]any{
				"profile": profile,
				"config":  applied,
			}, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
			return err
		},
	}
	cmd.Flags().StringVar(&model, "model", "", "프로파일을 확인할 모델 이름")
	return cmd
}

func writeExamples(cfg config.Config) error {
	promptDir := cfg.PromptTemplateDir
	if promptDir == "" {
		promptDir = config.DefaultPromptTemplateDir(cfg.Path)
	}
	benchmarkDir := cfg.BenchmarkDir
	if benchmarkDir == "" {
		benchmarkDir = config.DefaultBenchmarkDir(cfg.Path)
	}
	if err := os.MkdirAll(promptDir, 0o755); err != nil {
		return apperrors.New(apperrors.KindIO, "cmd.writeExamples", "프롬프트 디렉터리를 생성하지 못했습니다", err)
	}
	defaultPrompts := prompt.Default()
	files := map[string]string{
		filepath.Join(promptDir, cfg.PromptProfile+".chat_system.txt"):         defaultPrompts.ChatSystem + "\n",
		filepath.Join(promptDir, cfg.PromptProfile+".orchestrator_system.txt"): defaultPrompts.OrchestratorSystem + "\n",
		filepath.Join(promptDir, cfg.PromptProfile+".orchestrator_rules.txt"):  defaultPrompts.OrchestratorRules + "\n",
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return apperrors.New(apperrors.KindIO, "cmd.writeExamples", "프롬프트 예제 파일을 저장하지 못했습니다", err)
		}
	}

	if err := os.MkdirAll(benchmarkDir, 0o755); err != nil {
		return apperrors.New(apperrors.KindIO, "cmd.writeExamples", "벤치마크 디렉터리를 생성하지 못했습니다", err)
	}
	suite := benchmark.Suite{
		Name: "example",
		Cases: []benchmark.Case{
			{Name: "readme-summary", Prompt: "README.md 읽고 요약해줘", ExpectContains: []string{"cli", "ollama"}},
			{Name: "project-structure", Prompt: "현재 프로젝트 구조를 요약해줘", ExpectContains: []string{"cmd", "internal"}},
		},
	}
	payload, err := json.MarshalIndent(suite, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "cmd.writeExamples", "벤치마크 예제를 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(filepath.Join(benchmarkDir, "example-suite.json"), append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "cmd.writeExamples", "벤치마크 예제 파일을 저장하지 못했습니다", err)
	}
	return nil
}
