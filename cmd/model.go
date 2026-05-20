package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
)

func newModelCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "model",
		Short: "Ollama 모델을 관리합니다",
	}
	cmd.AddCommand(newModelListCmd())
	return cmd
}

func newModelListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "설치된 Ollama 모델 목록을 출력합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			client := newOllamaClient(runtime)
			models, err := client.ListModels(cmd.Context())
			if err != nil {
				return err
			}
			if len(models) == 0 {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "설치된 모델이 없습니다.")
				return err
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "%-40s %8s\n", "이름", "크기")
			fmt.Fprintf(w, "%-40s %8s\n", "----------------------------------------", "--------")
			for _, m := range models {
				fmt.Fprintf(w, "%-40s %8s\n", m.Name, formatBytes(m.Size))
			}
			return nil
		},
	}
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

