package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/mcp"
)

func newMCPCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "MCP 서버와 도구를 조회합니다",
	}
	cmd.AddCommand(newMCPListCmd())
	cmd.AddCommand(newMCPToolsCmd())
	cmd.AddCommand(newMCPHealthCmd())
	return cmd
}

func newMCPListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "설정된 MCP 서버 목록을 출력합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			for _, name := range manager.ServerNames() {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), name); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func newMCPToolsCmd() *cobra.Command {
	var server string

	cmd := &cobra.Command{
		Use:   "tools",
		Short: "MCP 서버의 도구 목록을 조회합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			toolsList, err := manager.ListTools(cmd.Context(), server)
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(toolsList, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
			return err
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "조회할 MCP 서버 이름")
	_ = cmd.MarkFlagRequired("server")
	return cmd
}

func newMCPHealthCmd() *cobra.Command {
	var server string

	cmd := &cobra.Command{
		Use:   "health",
		Short: "MCP 서버 연결 상태를 확인합니다",
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			defer manager.Close()
			if err := manager.Health(cmd.Context(), server); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "ok")
			return err
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "확인할 MCP 서버 이름")
	_ = cmd.MarkFlagRequired("server")
	return cmd
}
