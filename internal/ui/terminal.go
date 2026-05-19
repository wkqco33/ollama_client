package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/huh"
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

func (t *Terminal) ConfirmToolExecution(tool string, args map[string]any) (bool, error) {
	t.spinner.Stop()
	argsJSON, _ := json.MarshalIndent(args, "  ", "  ")

	var confirm bool
	err := huh.NewConfirm().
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

func (t *Terminal) WriteLongOutput(text string) error {
	t.spinner.Stop()
	lines := strings.Split(text, "\n")
	// 25줄 이상이면 Pager 사용 시도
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

		err := cmd.Run()
		if err == nil {
			return nil
		}
		// Pager 실행 실패 시 그냥 출력
	}

	_, err := io.WriteString(t.out, text)
	if !strings.HasSuffix(text, "\n") {
		_, _ = io.WriteString(t.out, "\n")
	}
	return err
}

type spinner struct {
	w       io.Writer
	enabled bool

	mu      sync.Mutex
	text    string
	running bool
	stopCh  chan struct{}
	doneCh  chan struct{}
	lineLen int
	frame   int
}

func newSpinner(w io.Writer, enabled bool) *spinner {
	return &spinner{
		w:       w,
		enabled: enabled && isTTYWriter(w),
	}
}

func (s *spinner) Start(text string) {
	if !s.enabled {
		return
	}

	s.mu.Lock()
	if s.running {
		s.text = text
		s.renderLocked()
		s.mu.Unlock()
		return
	}
	s.text = text
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})
	s.running = true
	s.renderLocked()
	stopCh := s.stopCh
	doneCh := s.doneCh
	s.mu.Unlock()

	go s.loop(stopCh, doneCh)
}

func (s *spinner) Update(text string) {
	if !s.enabled {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	s.text = text
	s.renderLocked()
}

func (s *spinner) Stop() {
	if !s.enabled {
		return
	}

	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	stopCh := s.stopCh
	doneCh := s.doneCh
	s.running = false
	s.stopCh = nil
	s.doneCh = nil
	s.mu.Unlock()

	close(stopCh)
	<-doneCh
}

func (s *spinner) loop(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	defer close(doneCh)

	for {
		select {
		case <-ticker.C:
			s.mu.Lock()
			if !s.running {
				s.mu.Unlock()
				s.clear()
				return
			}
			s.frame++
			s.renderLocked()
			s.mu.Unlock()
		case <-stopCh:
			s.clear()
			return
		}
	}
}

func (s *spinner) renderLocked() {
	frame := []string{"|", "/", "-", "\\"}[s.frame%4]
	line := fmt.Sprintf("\r%s %s", frame, s.text)
	padding := ""
	if len(line) < s.lineLen {
		padding = strings.Repeat(" ", s.lineLen-len(line))
	}
	_, _ = io.WriteString(s.w, line+padding)
	s.lineLen = len(line)
}

func (s *spinner) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lineLen == 0 {
		return
	}
	_, _ = io.WriteString(s.w, "\r"+strings.Repeat(" ", s.lineLen)+"\r")
	s.lineLen = 0
}

func isTTYWriter(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}
