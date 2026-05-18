package memory

import (
	"strings"
	"testing"

	"ollama_client/internal/prompt"
)

func TestManagerCompactsEntries(t *testing.T) {
	m := NewManager(2000)
	for i := 0; i < 8; i++ {
		m.Add("user", "", "message")
	}
	if len(m.entries) > 6 {
		t.Fatalf("len(entries) = %d, want <= 6", len(m.entries))
	}
	if m.summary == "" {
		t.Fatal("summary should not be empty")
	}
}

func TestBuildPromptIncludesRules(t *testing.T) {
	m := NewManager(4000)
	got := m.BuildPrompt("hello", nil, nil, prompt.Set{OrchestratorRules: "RULES"})
	if !strings.Contains(got, "RULES") {
		t.Fatal("BuildPrompt() should include prompt rules")
	}
}

func TestBuildAnswerPromptIncludesDraft(t *testing.T) {
	m := NewManager(4000)
	m.Add("tool", "file_read", "README contents")
	got := m.BuildAnswerPrompt("README를 요약해줘", "초안 요약")
	if !strings.Contains(got, "초안 요약") {
		t.Fatal("BuildAnswerPrompt() should include draft")
	}
	if !strings.Contains(got, "README contents") {
		t.Fatal("BuildAnswerPrompt() should include recent entries")
	}
}
