package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
)

func previewPrompt(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 60 {
		return s[:60] + "..."
	}
	return s
}

func newPresetCmd() *wcli.Command {
	cmd := &wcli.Command{
		Use:   "preset",
		Short: "pipe에서 재사용할 시스템 프롬프트 프리셋을 관리합니다 (내장: explain, review)",
	}
	cmd.AddCommand(newPresetListCmd())
	cmd.AddCommand(newPresetSaveCmd())
	cmd.AddCommand(newPresetShowCmd())
	cmd.AddCommand(newPresetDeleteCmd())
	return cmd
}

func newPresetListCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "list",
		Short: "저장된 프리셋 목록을 출력합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireNoArgs(ctx, "preset list 명령어는 인자를 받지 않습니다"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			out := outWriter(ctx)
			presets := runtime.Config.Presets

			// 내장 프리셋 (사용자 프리셋이 같은 이름으로 오버라이드하면 [user]로 표시)
			builtinNames := make([]string, 0, len(builtinPresets))
			for name := range builtinPresets {
				builtinNames = append(builtinNames, name)
			}
			sort.Strings(builtinNames)
			for _, name := range builtinNames {
				if _, overridden := presets[name]; overridden {
					continue
				}
				fmt.Fprintf(out, "%-20s  [builtin] %s\n", name, previewPrompt(builtinPresets[name]))
			}

			names := make([]string, 0, len(presets))
			for name := range presets {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				fmt.Fprintf(out, "%-20s  %s\n", name, previewPrompt(presets[name]))
			}

			if len(names) == 0 && len(builtinNames) == 0 {
				fmt.Fprintln(out, "저장된 프리셋이 없습니다.")
			}
			return nil
		},
	}
}

func newPresetSaveCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "save <name> <system-prompt>",
		Short: "시스템 프롬프트를 프리셋으로 저장합니다",
		Long: `사용 예:
  ollama-client preset save log-analyzer "You are a log analysis expert. Identify errors and their root causes."
  ollama-client preset save translator "Translate the text to Korean. Output only the translation."`,
		Run: func(ctx *wcli.Context) error {
			if len(ctx.Args) < 2 {
				return apperrors.New(apperrors.KindUsage, "cmd.presetSave", "프리셋 이름과 시스템 프롬프트를 입력하세요 (예: preset save <name> <prompt>)", nil)
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			name := ctx.Args[0]
			prompt := strings.TrimSpace(strings.Join(ctx.Args[1:], " "))
			if prompt == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.presetSave", "프롬프트가 비어 있습니다", nil)
			}
			runtime.Config.Presets[name] = prompt
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			fmt.Fprintf(outWriter(ctx), "프리셋 '%s'을 저장했습니다.\n", name)
			return nil
		},
	}
}

func newPresetShowCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "show <name>",
		Short: "프리셋의 시스템 프롬프트 전체를 출력합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireExactArgs(ctx, 1, "프리셋 이름을 지정하세요 (예: preset show <name>)"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			name := ctx.Args[0]
			prompt, ok := resolvePreset(runtime.Config, name)
			if !ok {
				return apperrors.New(apperrors.KindUsage, "cmd.presetShow",
					fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다", name), nil)
			}
			fmt.Fprintln(outWriter(ctx), prompt)
			return nil
		},
	}
}

func newPresetDeleteCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "delete <name>",
		Short: "프리셋을 삭제합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireExactArgs(ctx, 1, "삭제할 프리셋 이름을 지정하세요 (예: preset delete <name>)"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			name := ctx.Args[0]
			if _, ok := runtime.Config.Presets[name]; !ok {
				return apperrors.New(apperrors.KindUsage, "cmd.presetDelete",
					fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다", name), nil)
			}
			delete(runtime.Config.Presets, name)
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			fmt.Fprintf(outWriter(ctx), "프리셋 '%s'을 삭제했습니다.\n", name)
			return nil
		},
	}
}
