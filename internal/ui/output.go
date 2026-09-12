package ui

import (
	"errors"
	"io"
	"os/exec"
	"strings"
)

// defaultPager는 PAGER 환경변수가 없을 때 사용할 페이저다.
const defaultPager = "less -FIRX"

var errNoPager = errors.New("pager disabled")

// WriteLongOutput은 긴 텍스트를 출력한다. 출력 대상이 터미널이고 내용이 길면
// PAGER(기본 less -FIRX)로 넘기고, 그렇지 않으면 그대로 stdout에 쓴다.
func (t *Terminal) WriteLongOutput(text string) error {
	t.spinner.Stop()

	if len(strings.Split(text, "\n")) > 25 && isTTYWriter(t.out) {
		if err := t.page(text); err == nil {
			return nil
		}
	}

	_, err := io.WriteString(t.out, text)
	if !strings.HasSuffix(text, "\n") {
		_, _ = io.WriteString(t.out, "\n")
	}
	return err
}

// page는 PAGER로 텍스트를 출력한다.
// PAGER가 설정됐지만 비어 있으면(예: PAGER=) 페이저를 쓰지 않는다.
func (t *Terminal) page(text string) error {
	env := t.lookupEnvOr()
	pager, configured := env("PAGER")
	if !configured {
		pager = defaultPager
	}
	pager = strings.TrimSpace(pager)
	if pager == "" {
		return errNoPager
	}

	parts := strings.Fields(pager)
	if len(parts) == 0 {
		return errNoPager
	}

	cmd := exec.Command(parts[0], parts[1:]...)
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout = t.out
	cmd.Stderr = t.err
	return cmd.Run()
}
