package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"ollama_client/internal/app"
	"ollama_client/internal/rag"
)

func newRAGCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rag",
		Short: "로컬 RAG 인덱스를 관리합니다",
	}
	cmd.AddCommand(newRAGIndexCmd())
	cmd.AddCommand(newRAGSearchCmd())
	return cmd
}

func newRAGIndexCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "index [path]",
		Short: "작업 디렉터리 또는 지정 경로를 인덱싱합니다",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			root := runtime.WorkDir
			if len(args) > 0 {
				root = args[0]
			}

			// 기존 인덱스 로드 시도
			idx, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				// 로드 실패 시 새로 생성
				idx, err = rag.Build(root)
			} else {
				// 로드 성공 시 증분 업데이트
				idx, err = rag.Update(idx, root)
			}

			if err != nil {
				return err
			}
			if err := idx.Save(runtime.Config.RAGIndexPath); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "RAG 인덱스를 갱신했습니다: %s (%d chunks)\n", runtime.Config.RAGIndexPath, len(idx.Chunks))
			return err
		},
	}
}

func newRAGSearchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "search [query]",
		Short: "인덱스에서 질의를 검색합니다",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runtime, err := app.RuntimeFromContext(cmd.Context())
			if err != nil {
				return err
			}
			idx, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				return err
			}
			results := idx.Search(strings.Join(args, " "), 5)
			payload, err := json.MarshalIndent(results, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
			return err
		},
	}
}
