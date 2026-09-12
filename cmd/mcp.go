package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/mcp"
)

func newMCPCmd(registry *commandRegistry, path string) *wcli.Command {
	cmd := &wcli.Command{
		Use:   "mcp",
		Short: "MCP 서버와 도구를 조회합니다",
	}
	registry.register(cmd, path,
		newMCPListCmd(),
		newMCPToolsCmd(),
		newMCPHealthCmd(),
	)
	return cmd
}

func newMCPListCmd() *wcli.Command {
	var jsonOut bool

	cmd := &wcli.Command{
		Use:   "list",
		Short: "설정된 MCP 서버 목록을 출력합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			names := manager.ServerNames()

			if jsonOut {
				return writeJSON(outWriter(ctx), names)
			}

			for _, name := range names {
				if _, err := fmt.Fprintln(outWriter(ctx), name); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", "", false, "기계 판독용 JSON으로 출력합니다")
	return cmd
}

func newMCPToolsCmd() *wcli.Command {
	var server string

	cmd := &wcli.Command{
		Use:   "tools",
		Short: "MCP 서버의 도구 목록을 조회합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			toolsList, err := manager.ListTools(ctx.Context, server)
			if err != nil {
				return err
			}
			payload, err := json.MarshalIndent(toolsList, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(outWriter(ctx), string(payload))
			return err
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "", "조회할 MCP 서버 이름")
	_ = cmd.Flags().MarkRequired("server")
	return cmd
}

func newMCPHealthCmd() *wcli.Command {
	var server string

	cmd := &wcli.Command{
		Use:   "health",
		Short: "MCP 서버 연결 상태를 확인합니다",
		Run: func(ctx *wcli.Context) error {
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			manager := mcp.NewManager(runtime.Config, runtime.Logger)
			defer manager.Close()
			if err := manager.Health(ctx.Context, server); err != nil {
				return err
			}
			_, err = fmt.Fprintln(outWriter(ctx), "ok")
			return err
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "", "확인할 MCP 서버 이름")
	_ = cmd.Flags().MarkRequired("server")
	return cmd
}
