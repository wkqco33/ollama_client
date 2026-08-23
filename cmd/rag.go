package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/rag"
	"ollama_client/internal/ui"
)

func newRAGCmd() *wcli.Command {
	cmd := &wcli.Command{
		Use:   "rag",
		Short: "로컬 RAG 인덱스를 관리합니다",
	}
	cmd.AddCommand(newRAGIndexCmd())
	cmd.AddCommand(newRAGSearchCmd())
	cmd.AddCommand(newRAGQueryCmd())
	return cmd
}

func newRAGIndexCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "index [path]",
		Short: "작업 디렉터리 또는 지정 경로를 인덱싱합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireMaxArgs(ctx, 1, "인덱싱할 경로는 최대 1개만 지정할 수 있습니다"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			root := runtime.WorkDir
			if len(ctx.Args) > 0 {
				root = ctx.Args[0]
			}

			client := newOllamaClient(runtime)
			terminal := ui.NewTerminal(outWriter(ctx), errWriter(ctx), !runtime.Config.Debug)

			// 임베딩 모델 존재 확인 및 설치
			if err := ensureEmbeddingModelAvailable(ctx.Context, client, terminal, runtime.Config.RAGEmbeddingModel); err != nil {
				return err
			}

			// 기존 인덱스 로드 시도
			idx, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				// 로드 실패 시 새로 생성
				idx, err = rag.Build(ctx.Context, client, runtime.Config.RAGEmbeddingModel, root)
			} else {
				// 로드 성공 시 증분 업데이트
				idx, err = rag.Update(ctx.Context, client, runtime.Config.RAGEmbeddingModel, idx, root)
			}

			if err != nil {
				return err
			}
			if err := idx.Save(runtime.Config.RAGIndexPath); err != nil {
				return err
			}
			_, err = fmt.Fprintf(outWriter(ctx), "RAG 인덱스를 갱신했습니다: %s (%d chunks)\n", runtime.Config.RAGIndexPath, len(idx.Chunks))
			return err
		},
	}
}

func newRAGSearchCmd() *wcli.Command {
	return &wcli.Command{
		Use:   "search [query]",
		Short: "인덱스에서 질의를 검색합니다",
		Run: func(ctx *wcli.Context) error {
			if err := requireMinArgs(ctx, 1, "검색할 질의를 입력하세요 (예: rag search \"auth\"\")"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			idx, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				return err
			}

			client := newOllamaClient(runtime)
			results := idx.Search(ctx.Context, client, runtime.Config.RAGEmbeddingModel, strings.Join(ctx.Args, " "), 5)
			payload, err := json.MarshalIndent(results, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(outWriter(ctx), string(payload))
			return err
		},
	}
}

func newRAGQueryCmd() *wcli.Command {
	var autoIndex bool
	var topN int

	cmd := &wcli.Command{
		Use:   "query <question>",
		Short: "RAG 인덱스를 기반으로 질문에 답합니다",
		Long: `사용 예:
  ollama-client rag query "How is the ollama client initialized?"
  ollama-client rag query --auto-index "Where is authentication handled?"`,
		Run: func(ctx *wcli.Context) error {
			if err := requireMinArgs(ctx, 1, "질문을 입력하세요 (예: rag query \"...\")"); err != nil {
				return err
			}
			runtime, err := app.RuntimeFromContext(ctx.Context)
			if err != nil {
				return err
			}
			if err := requireModel(runtime, "cmd.rag.query"); err != nil {
				return err
			}

			terminal := ui.NewTerminal(outWriter(ctx), errWriter(ctx), !runtime.Config.Debug)
			question := strings.Join(ctx.Args, " ")
			client := newOllamaClient(runtime)

			// 임베딩 모델 존재 확인 및 설치
			if err := ensureEmbeddingModelAvailable(ctx.Context, client, terminal, runtime.Config.RAGEmbeddingModel); err != nil {
				return err
			}

			idx, err := rag.Load(runtime.Config.RAGIndexPath)
			if err != nil {
				if !autoIndex {
					return apperrors.New(apperrors.KindIO, "cmd.rag.query",
						"RAG 인덱스를 찾지 못했습니다. --auto-index 플래그로 자동 인덱싱하거나 먼저 'rag index'를 실행하세요", err)
				}
				terminal.StartStatus(fmt.Sprintf("'%s' 인덱싱 중...", runtime.WorkDir))
				idx, err = rag.Build(ctx.Context, client, runtime.Config.RAGEmbeddingModel, runtime.WorkDir)
				terminal.StopStatus()
				if err != nil {
					return err
				}
				if err := idx.Save(runtime.Config.RAGIndexPath); err != nil {
					return err
				}
				terminal.WriteErrorLine(fmt.Sprintf("인덱싱 완료: %d chunks", len(idx.Chunks)))
			}

			matches := idx.Search(ctx.Context, client, runtime.Config.RAGEmbeddingModel, question, topN)
			if len(matches) == 0 {
				terminal.WriteErrorLine("관련 문서를 찾지 못했습니다.")
				return nil
			}

			var ctxBuilder strings.Builder
			ctxBuilder.WriteString("Relevant code/documents from the local codebase:\n\n")
			for _, m := range matches {
				fmt.Fprintf(&ctxBuilder, "--- %s (lines %d-%d) ---\n%s\n\n", m.Path, m.StartLine, m.EndLine, m.Content)
			}

			const ragQueryBase = "You are a helpful assistant. Answer questions about the codebase using the provided context. Be concise and specific. Reference file paths and line numbers when relevant."
			ragQuerySystem := prependAgentMD(runtime.AgentSystemPrompt, ragQueryBase)
			userMsg := fmt.Sprintf("%s\n\n%s", question, ctxBuilder.String())

			ctxTimeout, cancel := context.WithTimeout(ctx.Context, runtime.Config.Timeout())
			defer cancel()

			terminal.StartStatus("답변 생성 중")
			defer terminal.StopStatus()

			var wroteOutput bool
			err = client.ChatStream(ctxTimeout, ollama.ChatRequest{
				Model: runtime.Config.Model,
				Messages: []ollama.Message{
					{Role: "system", Content: ragQuerySystem},
					{Role: "user", Content: userMsg},
				},
				Stream: true,
				Think:  runtime.Config.Think,
			}, func(chunk ollama.ChatStreamResponse) error {
				if chunk.Message.Content != "" {
					if !wroteOutput {
						terminal.StopStatus()
						wroteOutput = true
					}
					return terminal.WriteOutput(chunk.Message.Content)
				}
				return nil
			})
			if err != nil {
				return err
			}
			if wroteOutput {
				fmt.Fprintln(outWriter(ctx))
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&autoIndex, "auto-index", "", false, "인덱스가 없으면 현재 디렉터리를 자동으로 인덱싱합니다")
	cmd.Flags().IntVar(&topN, "top", "", 5, "검색 결과 개수")
	return cmd
}
