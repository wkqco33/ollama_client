package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
)

func newPresetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "preset",
		Short: "pipe/gen에서 재사용할 시스템 프롬프트 프리셋을 관리합니다",
	}
	cmd.AddCommand(newPresetListCmd())
	cmd.AddCommand(newPresetSaveCmd())
	cmd.AddCommand(newPresetShowCmd())
	cmd.AddCommand(newPresetDeleteCmd())
	return cmd
}

func newPresetListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "저장된 프리셋 목록을 출력합니다",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			presets := runtime.Config.Presets
			if len(presets) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "저장된 프리셋이 없습니다.")
				return nil
			}
			names := make([]string, 0, len(presets))
			for name := range presets {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				preview := presets[name]
				if len(preview) > 60 {
					preview = preview[:60] + "..."
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%-20s  %s\n", name, preview)
			}
			return nil
		},
	}
}

func newPresetSaveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "save <name> <system-prompt>",
		Short: "시스템 프롬프트를 프리셋으로 저장합니다",
		Example: `  ollama-client preset save log-analyzer "You are a log analysis expert. Identify errors and their root causes."
  ollama-client preset save translator "Translate the text to Korean. Output only the translation."`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			name := args[0]
			prompt := strings.TrimSpace(strings.Join(args[1:], " "))
			if prompt == "" {
				return apperrors.New(apperrors.KindUsage, "cmd.presetSave", "프롬프트가 비어 있습니다", nil)
			}
			runtime.Config.Presets[name] = prompt
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "프리셋 '%s'을 저장했습니다.\n", name)
			return nil
		},
	}
}

func newPresetShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "프리셋의 시스템 프롬프트 전체를 출력합니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			name := args[0]
			prompt, ok := runtime.Config.Presets[name]
			if !ok {
				return apperrors.New(apperrors.KindUsage, "cmd.presetShow",
					fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다", name), nil)
			}
			fmt.Fprintln(cmd.OutOrStdout(), prompt)
			return nil
		},
	}
}

func newPresetDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "프리셋을 삭제합니다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			name := args[0]
			if _, ok := runtime.Config.Presets[name]; !ok {
				return apperrors.New(apperrors.KindUsage, "cmd.presetDelete",
					fmt.Sprintf("프리셋 '%s'을 찾지 못했습니다", name), nil)
			}
			delete(runtime.Config.Presets, name)
			if err := runtime.Config.Save(true); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "프리셋 '%s'을 삭제했습니다.\n", name)
			return nil
		},
	}
}
