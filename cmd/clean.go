package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/config"
	"ollama_client/internal/ui"
)

type cleanOptions struct {
	MCP      bool
	RAG      bool
	Sessions bool
	All      bool
	DryRun   bool
	Yes      bool
}

type cleanTarget struct {
	label string
	path  string
	isDir bool
}

func newCleanCmd() *cobra.Command {
	var opts cleanOptions

	cmd := &cobra.Command{
		Use:   "clean",
		Short: "캐시 데이터를 삭제합니다",
		Long: `이 프로그램이 생성한 캐시 파일을 삭제합니다.

기본 동작 (플래그 없이 실행): MCP 캐시 + RAG 인덱스 삭제
세션 데이터는 --sessions 또는 --all 플래그로만 삭제할 수 있습니다.`,
		Example: `  ollama-client clean              # MCP 캐시 + RAG 인덱스 삭제
  ollama-client clean --all        # 전체 캐시 삭제 (세션 포함)
  ollama-client clean --sessions   # 세션 데이터만 삭제
  ollama-client clean --dry-run    # 삭제 대상 목록만 출력`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}

			cfg := runtime.Config
			targets := resolveCleanTargets(opts, cfg)

			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "삭제 대상:")
			for _, t := range targets {
				fmt.Fprintf(out, "  [%s] %s\n", t.label, t.path)
			}

			if opts.DryRun {
				fmt.Fprintln(out, "\n--dry-run 모드: 실제 삭제를 수행하지 않습니다.")
				return nil
			}

			if !opts.Yes {
				terminal := ui.NewTerminal(out, cmd.ErrOrStderr(), false)
				ok, err := terminal.Confirm("\n위 경로를 삭제하시겠습니까?")
				if err != nil {
					return apperrors.New(apperrors.KindIO, "cmd.clean", "확인 입력을 처리하지 못했습니다", err)
				}
				if !ok {
					fmt.Fprintln(out, "취소했습니다.")
					return nil
				}
			}

			return executeClean(out, targets)
		},
	}

	cmd.Flags().BoolVar(&opts.MCP, "mcp", false, "MCP 도구 캐시 삭제")
	cmd.Flags().BoolVar(&opts.RAG, "rag", false, "RAG 인덱스 삭제")
	cmd.Flags().BoolVar(&opts.Sessions, "sessions", false, "세션 데이터 삭제")
	cmd.Flags().BoolVar(&opts.All, "all", false, "모든 캐시 삭제 (MCP + RAG + 세션)")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "실제 삭제 없이 삭제 대상만 출력")
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "확인 프롬프트 없이 즉시 삭제")

	return cmd
}

func resolveCleanTargets(opts cleanOptions, cfg config.Config) []cleanTarget {
	anyExplicit := opts.MCP || opts.RAG || opts.Sessions || opts.All
	defaultClean := !anyExplicit

	var targets []cleanTarget

	if opts.All || opts.MCP || defaultClean {
		targets = append(targets, cleanTarget{
			label: "MCP 캐시",
			path:  config.DefaultMCPCachePath(cfg.Path),
			isDir: false,
		})
	}

	if opts.All || opts.RAG || defaultClean {
		targets = append(targets, cleanTarget{
			label: "RAG 인덱스",
			path:  config.DefaultRAGIndexPath(cfg.Path),
			isDir: false,
		})
	}

	if opts.All || opts.Sessions {
		targets = append(targets, cleanTarget{
			label: "세션 데이터",
			path:  config.DefaultSessionDir(cfg.Path),
			isDir: true,
		})
	}

	return targets
}

func executeClean(out io.Writer, targets []cleanTarget) error {
	for _, t := range targets {
		var err error
		if t.isDir {
			err = os.RemoveAll(t.path)
		} else {
			err = os.Remove(t.path)
		}

		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return apperrors.New(apperrors.KindIO, "cmd.clean",
				fmt.Sprintf("%s 삭제에 실패했습니다: %s", t.label, t.path), err)
		}

		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(out, "  건너뜀 [%s]: 파일이 없습니다\n", t.label)
		} else {
			fmt.Fprintf(out, "  삭제됨 [%s]: %s\n", t.label, t.path)
		}
	}
	return nil
}
