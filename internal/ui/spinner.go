package ui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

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
