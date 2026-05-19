package ui

import (
	"fmt"
	"io"
)

type Terminal struct {
	out     io.Writer
	err     io.Writer
	spinner *spinner
}

func NewTerminal(out, err io.Writer, enableStatus bool) *Terminal {
	return &Terminal{
		out:     out,
		err:     err,
		spinner: newSpinner(err, enableStatus),
	}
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

func (t *Terminal) WriteThinkingHeader() error {
	t.spinner.Stop()
	if !isTTYWriter(t.out) {
		return nil
	}
	_, err := fmt.Fprint(t.out, "\033[2m[생각 중...]\n\033[0m")
	return err
}

func (t *Terminal) WriteThinking(text string) error {
	if !isTTYWriter(t.out) {
		return nil
	}
	_, err := fmt.Fprintf(t.out, "\033[2m%s\033[0m", text)
	return err
}

func (t *Terminal) WriteThinkingEnd() error {
	if !isTTYWriter(t.out) {
		return nil
	}
	_, err := fmt.Fprintln(t.out)
	return err
}
