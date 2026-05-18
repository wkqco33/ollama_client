package cmd

import (
	"time"

	"ollama_client/internal/session"
)

func prepareSessionRecord(store *session.Store, sessionID string, fork bool, command, model, workDir, traceID string) (*session.Record, []session.Message, error) {
	if sessionID == "" {
		record, err := store.Create(command, model, workDir, traceID)
		return record, nil, err
	}

	base, err := store.Load(sessionID)
	if err != nil {
		return nil, nil, err
	}
	history := append([]session.Message(nil), base.Messages...)
	if fork {
		record, err := store.Fork(base, command, model, workDir, traceID)
		return record, history, err
	}
	base.Command = command
	base.Model = model
	base.WorkDir = workDir
	base.TraceID = traceID
	if err := store.Save(&base); err != nil {
		return nil, nil, err
	}
	return &base, history, nil
}

func appendMessage(store *session.Store, record *session.Record, role, name, content string, meta map[string]any) {
	if store == nil || record == nil {
		return
	}
	_ = store.Append(record.ID, session.Message{
		Role:      role,
		Name:      name,
		Content:   content,
		Meta:      meta,
		Timestamp: time.Now().UTC(),
	})
}
