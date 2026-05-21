package prompt

import (
	"strings"
	"testing"

	"ollama_client/internal/ollama"
)

func TestMinimizeText(t *testing.T) {
	input := "hello\n\n\n\nworld\n\n\n"
	expected := "hello\n\nworld"
	result := MinimizeText(input)
	if result != expected {
		t.Fatalf("MinimizeText(%q) = %q, want %q", input, result, expected)
	}
}

func TestLimitTextMiddleTruncate(t *testing.T) {
	input := strings.Repeat("A", 1000)
	result := LimitTextMiddleTruncate(input, 200)
	if !strings.Contains(result, "축소됨") {
		t.Fatalf("expected middle truncation notice, got %q", result)
	}
	if len(result) >= 1000 {
		t.Fatalf("expected length to be less than 1000, got %d", len(result))
	}
}

func TestTrimHistory(t *testing.T) {
	messages := []ollama.Message{
		{Role: "system", Content: "system prompt"},
		{Role: "user", Content: strings.Repeat("U", 1500)},
		{Role: "assistant", Content: strings.Repeat("A", 1500)},
	}

	budget := 1000
	trimmed := TrimHistory(messages, budget)

	totalLen := 0
	for _, m := range trimmed {
		totalLen += len(m.Content)
	}

	if totalLen > budget {
		t.Fatalf("total length %d exceeds budget %d", totalLen, budget)
	}

	// 첫 시스템 프롬프트가 보존되었는지 검사
	if trimmed[0].Role != "system" || trimmed[0].Content != "system prompt" {
		t.Fatalf("system prompt was not preserved or modified: %#v", trimmed[0])
	}
}
