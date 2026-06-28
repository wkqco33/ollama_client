package apperrors

import (
	"errors"
	"fmt"
)

type Kind string

const (
	KindUsage    Kind = "usage"
	KindConfig   Kind = "config"
	KindIO       Kind = "io"
	KindModel    Kind = "model"
	KindTool     Kind = "tool"
	KindInternal Kind = "internal"
)

type Error struct {
	Kind    Kind
	Op      string
	Message string
	Err     error
}

func New(kind Kind, op, message string, err error) error {
	return &Error{
		Kind:    kind,
		Op:      op,
		Message: message,
		Err:     err,
	}
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}

	if e.Err == nil {
		return fmt.Sprintf("%s: %s", e.Op, e.Message)
	}

	return fmt.Sprintf("%s: %s: %v", e.Op, e.Message, e.Err)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func UserMessage(err error, debug bool) string {
	if err == nil {
		return ""
	}
	if debug {
		return err.Error()
	}

	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Message
	}

	// apperrors로 감싸지 않은 에러(cobra의 unknown command/flag 등)는
	// 원본 메시지를 그대로 노출해 사용자가 원인과 해결법을 알 수 있게 한다.
	return err.Error()
}

func IsKind(err error, kind Kind) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == kind
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}

	var appErr *Error
	if !errors.As(err, &appErr) {
		return 1
	}

	switch appErr.Kind {
	case KindUsage:
		return 2
	case KindConfig:
		return 3
	case KindIO:
		return 4
	case KindModel:
		return 5
	case KindTool:
		return 6
	default:
		return 1
	}
}
