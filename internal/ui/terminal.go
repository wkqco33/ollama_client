package ui

import (
	"fmt"
	"io"
	"os"
)

type Terminal struct {
	out         io.Writer
	err         io.Writer
	in          io.Reader
	spinner     *spinner
	color       bool
	noInput     bool
	autoConfirm bool
	lookupEnv   func(string) (string, bool)
}

func NewTerminal(out, errw io.Writer, enableStatus bool) *Terminal {
	return &Terminal{
		out:       out,
		err:       errw,
		in:        os.Stdin,
		spinner:   newSpinner(errw, enableStatus),
		color:     true,
		lookupEnv: os.LookupEnv,
	}
}

// SetEnvLookup은 환경변수 조회 함수를 주입한다(테스트 격리용).
func (t *Terminal) SetEnvLookup(fn func(string) (string, bool)) *Terminal {
	if fn != nil {
		t.lookupEnv = fn
	}
	return t
}

func (t *Terminal) lookupEnvOr() func(string) (string, bool) {
	if t.lookupEnv != nil {
		return t.lookupEnv
	}
	return os.LookupEnv
}

// SetInput은 대화형 입력 소스를 지정한다(테스트 및 컨텍스트 주입용).
func (t *Terminal) SetInput(in io.Reader) *Terminal {
	if in != nil {
		t.in = in
	}
	return t
}

// SetColor는 ANSI 색상 출력 사용 여부를 지정한다.
func (t *Terminal) SetColor(enabled bool) *Terminal {
	t.color = enabled
	return t
}

// SetNoInput은 모든 대화형 프롬프트를 금지한다(--no-input).
func (t *Terminal) SetNoInput(disabled bool) *Terminal {
	t.noInput = disabled
	return t
}

// SetAutoConfirm은 확인 프롬프트를 묻지 않고 승인한다(--yes).
func (t *Terminal) SetAutoConfirm(enabled bool) *Terminal {
	t.autoConfirm = enabled
	return t
}

// CanPrompt는 대화형 확인이 가능한 환경인지 반환한다.
func (t *Terminal) CanPrompt() bool {
	return !t.noInput && isTTYReader(t.in)
}

// colorEnabled는 색상을 쓸 수 있는 환경인지 반환한다.
func (t *Terminal) colorEnabled() bool {
	return t.color && isTTYWriter(t.out)
}

func (t *Terminal) StartStatus(text string) {
	t.spinner.Start(text)
}

func (t *Terminal) UpdateStatus(text string) {
	t.spinner.Update(text)
}

func (t *Terminal) StopStatus() {
	t.spinner.Stop()
}

func (t *Terminal) WriteOutput(text string) error {
	t.spinner.Stop()
	_, err := io.WriteString(t.out, text)
	return err
}

func (t *Terminal) WriteErrorLine(text string) error {
	t.spinner.Stop()
	_, err := fmt.Fprintln(t.err, text)
	return err
}

// WriteThinkingHeader는 thinking 출력의 시작을 알린다.
// 진행 상황이므로 결과(stdout)가 아니라 stderr로 내보낸다.
func (t *Terminal) WriteThinkingHeader() error {
	t.spinner.Stop()
	if !t.colorEnabled() {
		return nil
	}
	_, err := fmt.Fprint(t.err, "\033[2m[생각 중...]\n\033[0m")
	return err
}

// WriteThinking은 thinking 청크를 stderr로 내보낸다.
func (t *Terminal) WriteThinking(text string) error {
	if !t.colorEnabled() {
		return nil
	}
	_, err := fmt.Fprintf(t.err, "\033[2m%s\033[0m", text)
	return err
}

// WriteThinkingEnd는 thinking 출력의 끝을 표시한다.
func (t *Terminal) WriteThinkingEnd() error {
	if !t.colorEnabled() {
		return nil
	}
	_, err := fmt.Fprintln(t.err)
	return err
}
