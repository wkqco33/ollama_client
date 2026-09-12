package ui

import (
	"encoding/json"
	"fmt"

	"github.com/charmbracelet/huh"

	"ollama_client/internal/apperrors"
)

// Interactor는 사용자 확인/선택 상호작용 인터페이스다. 테스트에서 페이크로 교체한다.
type Interactor interface {
	Confirm(title string) (bool, error)
	ConfirmToolExecution(tool string, args map[string]any) (bool, error)
	SelectFromList(title string, items []string) (int, error)
}

var _ Interactor = (*Terminal)(nil)

func (t *Terminal) ConfirmToolExecution(tool string, args map[string]any) (bool, error) {
	t.spinner.Stop()
	if t.autoConfirm {
		return true, nil
	}
	if err := t.requireInteractive("ui.ConfirmToolExecution"); err != nil {
		return false, err
	}

	argsJSON, err := json.MarshalIndent(args, "  ", "  ")
	if err != nil {
		return false, err
	}

	var confirm bool
	err = huh.NewConfirm().
		Title(fmt.Sprintf("[도구 실행 승인]\n도구: %s\n인자: %s\n실행하시겠습니까?", tool, string(argsJSON))).
		Affirmative("Yes").
		Negative("No").
		Value(&confirm).
		Run()

	if err != nil {
		return false, err
	}
	return confirm, nil
}

func (t *Terminal) Confirm(title string) (bool, error) {
	t.spinner.Stop()
	if t.autoConfirm {
		return true, nil
	}
	if err := t.requireInteractive("ui.Confirm"); err != nil {
		return false, err
	}

	var confirm bool
	err := huh.NewConfirm().
		Title(title).
		Affirmative("Yes").
		Negative("No").
		Value(&confirm).
		Run()
	if err != nil {
		return false, err
	}
	return confirm, nil
}

func (t *Terminal) SelectFromList(title string, items []string) (int, error) {
	t.spinner.Stop()
	if len(items) == 0 {
		return -1, fmt.Errorf("no items to select")
	}
	if err := t.requireInteractive("ui.SelectFromList"); err != nil {
		return -1, err
	}

	var choice int
	options := make([]huh.Option[int], len(items))
	for i, item := range items {
		options[i] = huh.NewOption(item, i)
	}

	err := huh.NewSelect[int]().
		Title(title).
		Options(options...).
		Value(&choice).
		Run()

	if err != nil {
		return -1, err
	}

	return choice, nil
}

// requireInteractive는 대화형 입력이 불가능한 환경에서 사용법 오류를 반환한다.
func (t *Terminal) requireInteractive(op string) error {
	if t.CanPrompt() {
		return nil
	}

	reason := "표준 입력이 터미널이 아닙니다"
	if t.noInput {
		reason = "--no-input이 지정됐습니다"
	}

	return apperrors.New(apperrors.KindUsage, op,
		"대화형 확인이 필요한 작업이지만 "+reason+".\n대화형 확인 없이 실행하려면 --yes 플래그를 사용하거나 값을 인자로 지정하세요", nil)
}
