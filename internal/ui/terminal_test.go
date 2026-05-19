package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteOutputWritesText(t *testing.T) {
	var out bytes.Buffer
	var errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, true)

	if err := term.WriteOutput("hello"); err != nil {
		t.Fatalf("WriteOutput() error = %v", err)
	}
	if out.String() != "hello" {
		t.Fatalf("out = %q, want %q", out.String(), "hello")
	}
}

func TestWriteLongOutputAddsTrailingNewline(t *testing.T) {
	var out bytes.Buffer
	var errOut bytes.Buffer
	term := NewTerminal(&out, &errOut, false)

	if err := term.WriteLongOutput("hello"); err != nil {
		t.Fatalf("WriteLongOutput() error = %v", err)
	}
	if out.String() != "hello\n" {
		t.Fatalf("out = %q, want %q", out.String(), "hello\n")
	}
}

func TestSelectFromListRejectsEmptyItems(t *testing.T) {
	term := NewTerminal(&bytes.Buffer{}, &bytes.Buffer{}, false)
	_, err := term.SelectFromList("title", nil)
	if err == nil {
		t.Fatal("SelectFromList() expected error")
	}
	if !strings.Contains(err.Error(), "no items") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDisabledSpinnerNoops(t *testing.T) {
	var buf bytes.Buffer
	s := newSpinner(&buf, true)
	s.Start("working")
	s.Update("still working")
	s.Stop()
	if buf.Len() != 0 {
		t.Fatalf("disabled spinner should not write output, got %q", buf.String())
	}
}
