package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
	"ollama_client/internal/modelprofile"
	"ollama_client/internal/prompt"
)

func newConfigCmd(registry *commandRegistry, path string) *wcli.Command {
	cmd := &wcli.Command{
		Use:   "config",
		Short: "설정 파일을 조회하거나 생성합니다",
	}
	registry.register(cmd, path,
		newConfigInitCmd(),
		newConfigShowCmd(),
		newConfigProfileCmd(),
		newConfigSetCmd(registry, path+" set"),
	)
	return cmd
}

func newConfigSetCmd(registry *commandRegistry, path string) *wcli.Command {
	cmd := &wcli.Command{
		Use:   "set",
		Short: "설정 값을 업데이트합니다",
	}
	registry.register(cmd, path,
		newConfigSetModelCmd(),
		newConfigSetProfileCmd(),
	)
	return cmd
}

var validProfiles = []string{"auto", "manual", "small", "gemma", "qwen", "llama3", "deepseek"}

func newConfigSetProfileCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "profile <name>",
		Short: "모델 프로파일을 설정합니다 (auto|manual|small|gemma|qwen|llama3|deepseek)",
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) != 1 {
				return apperrors.New(apperrors.KindUsage, "cmd.configSetProfile",
					"설정할 프로파일 이름을 지정하세요 (auto|manual|small|gemma|qwen|llama3|deepseek)", nil)
			}
			name := ctx.Args[0]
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
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			runtime.Config.ModelProfile = name
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			_, err = fmt.Fprintf(outWriter(ctx), "모델 프로파일이 '%s'로 설정됐습니다: %s\n", name, runtime.Config.Path)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configSetProfile", "결과를 출력하지 못했습니다", err)
			}
			return nil
		},
	}
}

func newConfigSetModelCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "model [name]",
		Short: "기본 모델을 설정합니다. 인자 없이 실행하면 설치된 모델 목록에서 선택합니다",
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) > 1 {
				return apperrors.New(apperrors.KindUsage, "cmd.configSetModel", "모델 이름은 최대 1개만 지정할 수 있습니다", nil)
			}

			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}

			var modelName string
			if len(ctx.Args) == 1 {
				modelName = ctx.Args[0]
			} else {
				client := newOllamaClient(runtime)
				models, err := client.ListModels(ctx.Context)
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
				terminal := newTerminal(ctx, runtime, false)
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
			_, err = fmt.Fprintf(outWriter(ctx), "기본 모델이 '%s'로 설정됐습니다: %s\n", modelName, runtime.Config.Path)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configSetModel", "결과를 출력하지 못했습니다", err)
			}
			return nil
		},
	}
}

func newConfigInitCmd() *wcli.Command {
	var force bool
	var withExamples bool

	cmd := &wcli.Command{
		Use:   "init",
		Short: "기본 설정 파일을 생성합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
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

			_, err = fmt.Fprintf(outWriter(ctx), "설정 파일을 생성했습니다: %s\n", runtime.Config.Path)
			if err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configInit", "결과를 출력하지 못했습니다", err)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&force, "force", "", false, "기존 설정 파일을 덮어씁니다")
	cmd.Flags().BoolVar(&withExamples, "with-examples", "", false, "예제 프롬프트와 벤치마크 파일을 함께 생성합니다")
	return cmd
}

func newConfigShowCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "show",
		Short: "현재 설정을 출력합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}

			payload, err := json.MarshalIndent(runtime.Config, "", "  ")
			if err != nil {
				return apperrors.New(apperrors.KindInternal, "cmd.configShow", "설정을 직렬화하지 못했습니다", err)
			}

			// 설정 경로는 상태 정보이므로 stderr로, JSON 본문만 stdout으로 출력한다(파이프 안전).
			fmt.Fprintf(errWriter(ctx), "설정 파일: %s\n", runtime.Config.Path)
			if _, err := fmt.Fprintf(outWriter(ctx), "%s\n", payload); err != nil {
				return apperrors.New(apperrors.KindIO, "cmd.configShow", "결과를 출력하지 못했습니다", err)
			}

			return nil
		},
	}
}

func newConfigProfileCmd() *wcli.Command {
	var model string

	cmd := &wcli.Command{
		Use:   "profile",
		Short: "모델 프로파일 적용 결과를 출력합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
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
			_, err = fmt.Fprintln(outWriter(ctx), string(payload))
			return err
		},
	}
	cmd.Flags().StringVar(&model, "model", "", "", "프로파일을 확인할 모델 이름")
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
