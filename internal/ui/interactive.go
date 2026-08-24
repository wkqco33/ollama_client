package ui

import (
	"encoding/json"
	"fmt"

	"github.com/charmbracelet/huh"
)

// Interactor는 사용자 상호작용(확인/선택)을 추상화한 인터페이스다.
// *Terminal이 이를 구현하며, 테스트에서는 페이크 구현으로 교체해
// 승인/선택 분기 로직을 단위 검증할 수 있다.
type Interactor interface {
	Confirm(title string) (bool, error)
	ConfirmToolExecution(tool string, args map[string]any) (bool, error)
	SelectFromList(title string, items []string) (int, error)
}

var _ Interactor = (*Terminal)(nil)

func (t *Terminal) ConfirmToolExecution(tool string, args map[string]any) (bool, error) {
	t.spinner.Stop()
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
