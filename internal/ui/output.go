package ui

import (
	"io"
	"os"
	"os/exec"
	"strings"
)

func (t *Terminal) WriteLongOutput(text string) error {
	t.spinner.Stop()
	lines := strings.Split(text, "\n")
	if len(lines) > 25 {
		pager := os.Getenv("PAGER")
		if pager == "" {
			pager = "less -R"
		}

		cmdParts := strings.Fields(pager)
		cmd := exec.Command(cmdParts[0], cmdParts[1:]...)
		cmd.Stdin = strings.NewReader(text)
		cmd.Stdout = t.out
		cmd.Stderr = t.err

		if err := cmd.Run(); err == nil {
			return nil
		}
	}

	_, err := io.WriteString(t.out, text)
	if !strings.HasSuffix(text, "\n") {
		_, _ = io.WriteString(t.out, "\n")
	}
	return err
}
