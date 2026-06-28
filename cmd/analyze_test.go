package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ollama_client/internal/ui"
)

func TestBuildFileMessage_Text(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("  본문 내용  "), 0o644); err != nil {
		t.Fatal(err)
	}

	terminal := ui.NewTerminal(io.Discard, io.Discard, true)
	msg, err := buildFileMessage(context.Background(), terminal, path, "요약해")
	if err != nil {
		t.Fatalf("예상치 못한 에러: %v", err)
	}
	if msg.Role != "user" {
		t.Errorf("role 불일치: %q", msg.Role)
	}
	if len(msg.Images) != 0 {
		t.Errorf("텍스트 파일에 이미지가 포함됨: %v", msg.Images)
	}
	if !strings.Contains(msg.Content, "본문 내용") || !strings.Contains(msg.Content, "Instruction: 요약해") {
		t.Errorf("content 형식 불일치: %q", msg.Content)
	}
}

func TestBuildFileMessage_MissingFile(t *testing.T) {
	terminal := ui.NewTerminal(io.Discard, io.Discard, true)
	_, err := buildFileMessage(context.Background(), terminal, "/nonexistent/path.txt", "요약")
	if err == nil {
		t.Fatal("존재하지 않는 파일에 대해 에러가 반환되지 않음")
	}
}
