package cmd

import (
	"github.com/spf13/cobra"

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

func prepareCommandSession(cmd *cobra.Command, sessionID string, forkSession bool, command string) (commandSession, error) {
	runtime, err := app.RuntimeFromContext(cmd.Context())
	if err != nil {
		return commandSession{}, err
	}
	if err := requireModel(runtime, "cmd."+command); err != nil {
		return commandSession{}, err
	}

	terminal := ui.NewTerminal(cmd.OutOrStdout(), cmd.ErrOrStderr(), !runtime.Config.Debug)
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
		return apperrors.New(apperrors.KindConfig, op, "모델 이름이 비어 있습니다. --model 또는 config init으로 설정하세요", nil)
	}
	return nil
}

func newOllamaClient(runtime *app.Runtime) *ollama.Client {
	return ollama.NewClient(runtime.Config.Host, runtime.Config.Timeout(), runtime.Logger)
}
