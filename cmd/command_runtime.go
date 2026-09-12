package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/ollama"
	"ollama_client/internal/session"
	"ollama_client/internal/ui"
)

type commandSession struct {
	Runtime  *app.Runtime
	Terminal *ui.Terminal
	Store    *session.Store
	Record   *session.Record
	History  []session.Message
}

func prepareCommandSession(ctx *wcli.Context, sessionID string, forkSession bool, command string) (commandSession, error) {
	runtime, err := app.RuntimeFromContext(ctx.Context)
	if err != nil {
		return commandSession{}, err
	}
	if err := requireModel(runtime, "cmd."+command); err != nil {
		return commandSession{}, err
	}

	terminal := newTerminal(ctx, runtime, !runtime.Config.Debug)
	store := session.NewStore(runtime.Config.SessionDir)
	record, history, err := prepareSessionRecord(store, sessionID, forkSession, command, runtime.Config.Model, runtime.WorkDir, runtime.TraceID)
	if err != nil {
		return commandSession{}, err
	}

	return commandSession{
		Runtime:  runtime,
		Terminal: terminal,
		Store:    store,
		Record:   record,
		History:  history,
	}, nil
}

func requireModel(runtime *app.Runtime, op string) error {
	if runtime == nil {
		return apperrors.New(apperrors.KindInternal, op, "runtime이 초기화되지 않았습니다", nil)
	}
	if runtime.Config.Model == "" {
		return apperrors.New(apperrors.KindConfig, op, "모델 이름이 비어 있습니다. --model 또는 config set model <이름>으로 설정하세요", nil)
	}
	return nil
}

func ensureModelAvailable(ctx context.Context, client ModelClient, interactor ui.Interactor, model string) error {
	models, err := client.ListModels(ctx)
	if err != nil {
		// Ollama 서버 자체가 없는 경우 → 이후 chat/run에서 명확한 에러가 나므로 패스
		return nil
	}

	target := model
	if !strings.Contains(target, ":") {
		target += ":latest"
	}
	for _, m := range models {
		if m.Name == target || m.Name == model {
			return nil
		}
	}

	ok, err := interactor.Confirm(fmt.Sprintf("모델 '%s'이 로컬에 없습니다. 다운로드하시겠습니까?", model))
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.New(apperrors.KindConfig, "ensureModelAvailable", "모델 다운로드를 취소했습니다", nil)
	}

	terminal, _ := interactor.(*ui.Terminal)
	if terminal != nil {
		terminal.StartStatus(fmt.Sprintf("'%s' 다운로드 중...", model))
		defer terminal.StopStatus()
	}

	return client.PullModel(ctx, model, func(p ollama.PullProgress) {
		if p.Total > 0 {
			pct := p.Completed * 100 / p.Total
			if terminal != nil {
				terminal.UpdateStatus(fmt.Sprintf("'%s' 다운로드 중... %d%% (%s)", model, pct, p.Status))
			}
		} else if terminal != nil {
			terminal.UpdateStatus(fmt.Sprintf("'%s' %s", model, p.Status))
		}
	})
}

func ensureEmbeddingModelAvailable(ctx context.Context, client ModelClient, interactor ui.Interactor, model string) error {
	models, err := client.ListModels(ctx)
	if err != nil {
		return apperrors.New(apperrors.KindModel, "ensureEmbeddingModelAvailable", "Ollama 서버 목록 조회 실패. Ollama가 구동 중인지 확인하세요", err)
	}

	target := model
	if !strings.Contains(target, ":") {
		target += ":latest"
	}
	for _, m := range models {
		if m.Name == target || m.Name == model {
			return nil
		}
	}

	ok, err := interactor.Confirm(fmt.Sprintf("임베딩 모델 '%s'이 로컬에 없습니다. 다운로드하시겠습니까?", model))
	if err != nil {
		return err
	}
	if !ok {
		msg := fmt.Sprintf("임베딩 모델 '%s'이 누락되어 RAG 인덱싱을 수행할 수 없습니다.\n수동 다운로드 명령: ollama pull %s", model, model)
		return apperrors.New(apperrors.KindConfig, "ensureEmbeddingModelAvailable", msg, nil)
	}

	terminal, _ := interactor.(*ui.Terminal)
	if terminal != nil {
		terminal.StartStatus(fmt.Sprintf("임베딩 모델 '%s' 다운로드 중...", model))
		defer terminal.StopStatus()
	}

	return client.PullModel(ctx, model, func(p ollama.PullProgress) {
		if p.Total > 0 {
			pct := p.Completed * 100 / p.Total
			if terminal != nil {
				terminal.UpdateStatus(fmt.Sprintf("'%s' 다운로드 중... %d%% (%s)", model, pct, p.Status))
			}
		} else if terminal != nil {
			terminal.UpdateStatus(fmt.Sprintf("'%s' %s", model, p.Status))
		}
	})
}

func newOllamaClient(runtime *app.Runtime) ModelClient {
	return ollama.NewClient(runtime.Config.Host, runtime.Config.Timeout(), runtime.Logger)
}

// newTerminal은 런타임 설정(색상·입력·확인 정책)을 반영한 UI 터미널을 만든다.
func newTerminal(ctx *wcli.Context, runtime *app.Runtime, enableStatus bool) *ui.Terminal {
	terminal := ui.NewTerminal(outWriter(ctx), errWriter(ctx), enableStatus)
	terminal.SetInput(inReader(ctx))
	terminal.SetColor(!runtime.NoColor)
	terminal.SetNoInput(runtime.NoInput)
	terminal.SetAutoConfirm(runtime.Yes)
	return terminal
}

// prependAgentMD는 AGENT.md 내용을 시스템 프롬프트 앞에 붙인다.
// agentMD가 비어 있으면 sysPrompt를 그대로 반환한다.
func prependAgentMD(agentMD, sysPrompt string) string {
	if agentMD == "" {
		return sysPrompt
	}
	return agentMD + "\n\n---\n\n" + sysPrompt
}
