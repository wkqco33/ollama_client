package tools

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"ollama_client/internal/config"
)

func TestFileReadToolSupportsLineRange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	tool := FileReadTool{}
	result, err := tool.Call(context.Background(), Invocation{
		RawArgs: map[string]any{
			"path":       "a.txt",
			"line_start": 2,
			"line_end":   3,
		},
		Config:  config.Default(),
		WorkDir: dir,
		Logger:  slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result.Content != "two\nthree" {
		t.Fatalf("result.Content = %q, want %q", result.Content, "two\nthree")
	}
}

func TestFileReadToolAcceptsFilenameAlias(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "README.md")
	if err := os.WriteFile(path, []byte("# title\nbody\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	tool := FileReadTool{}
	result, err := tool.Call(context.Background(), Invocation{
		RawArgs: map[string]any{
			"filename": "README.md",
			"count":    1,
		},
		Config:  config.Default(),
		WorkDir: dir,
		Logger:  slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result.Content != "# title" {
		t.Fatalf("result.Content = %q, want %q", result.Content, "# title")
	}
}

func TestValidateShellCommandRejectsDangerousPattern(t *testing.T) {
	if err := validateShellCommand("rm -rf /"); err == nil {
		t.Fatal("validateShellCommand() should reject dangerous command")
	}
}

func TestEnforcePolicyDeny(t *testing.T) {
	if err := enforcePolicy("shell", "deny"); err == nil {
		t.Fatal("enforcePolicy() should reject deny policy")
	}
}
