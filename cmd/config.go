package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
	"ollama_client/internal/modelprofile"
	"ollama_client/internal/prompt"
	"ollama_client/internal/ui"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "설정 파일을 조회하거나 생성합니다",
	}

	cmd.AddCommand(newConfigInitCmd())
	cmd.AddCommand(newConfigShowCmd())
	cmd.AddCommand(newConfigProfileCmd())
	cmd.AddCommand(newConfigSetCmd())

	return cmd
}

func newConfigSetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set",
		Short: "설정 값을 업데이트합니다",
	}
	cmd.AddCommand(newConfigSetModelCmd())
	cmd.AddCommand(newConfigSetProfileCmd())
	return cmd
}

var validProfiles = []string{"auto", "manual", "small", "gemma", "qwen", "llama3", "deepseek"}

func newConfigSetProfileCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "profile <name>",
		Short: "모델 프로파일을 설정합니다 (auto|manual|small|gemma|qwen|llama3|deepseek)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			valid := false
			for _, p := range validProfiles {
				if p == name {
					valid = true
					break
				}
			}
			if !valid {
				return apperrors.New(apperrors.KindUsage, "cmd.configSetProfile",
					fmt.Sprintf("유효하지 않은 프로파일: '%s'. 가능한 값: auto, manual, small, gemma, qwen, llama3, deepseek", name), nil)
			}
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			runtime.Config.ModelProfile = name
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "모델 프로파일이 '%s'로 설정됐습니다: %s\n", name, runtime.Config.Path)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configSetProfile", "결과를 출력하지 못했습니다", err)
			}
			return nil
		},
	}
}

func newConfigSetModelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "model [name]",
		Short: "기본 모델을 설정합니다. 인자 없이 실행하면 설치된 모델 목록에서 선택합니다",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			var modelName string
			if len(args) == 1 {
				modelName = args[0]
			} else {
				client := newOllamaClient(runtime)
				models, err := client.ListModels(cmd.Context())
				if err != nil {
					return err
				}
				if len(models) == 0 {
					return apperrors.New(apperrors.KindConfig, "cmd.configSetModel", "설치된 모델이 없습니다. 먼저 ollama pull로 모델을 설치하세요", nil)
				}
				names := make([]string, len(models))
				for i, m := range models {
					names[i] = fmt.Sprintf("%-36s %s", m.Name, formatBytes(m.Size))
				}
				terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), true)
				idx, err := terminal.SelectFromList("기본 모델 선택", names)
				if err != nil {
					return err
				}
				modelName = models[idx].Name
			}

			runtime.Config.Model = modelName
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "기본 모델이 '%s'로 설정됐습니다: %s\n", modelName, runtime.Config.Path)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configSetModel", "결과를 출력하지 못했습니다", err)
			}
			return nil
		},
	}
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
	return nil
}
