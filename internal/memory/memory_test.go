package memory

import (
	"strings"
	"testing"

	"ollama_client/internal/prompt"
)

func TestManagerCompactsEntries(t *testing.T) {
	m := NewManager(1000, 0, 0)
	for i := 0; i < 45; i++ {
		m.Add("user", "", "message")
	}
	if len(m.entries) > m.recentLimit {
		t.Fatalf("len(entries) = %d, want <= %d", len(m.entries), m.recentLimit)
	}
	if m.summary == "" {
		t.Fatal("summary should not be empty")
	}
}

func TestBuildPromptIncludesRules(t *testing.T) {
	m := NewManager(1000, 0, 0)
	got := m.BuildPrompt("hello", nil, nil, prompt.Set{OrchestratorRules: "RULES"})
	if !strings.Contains(got, "RULES") {
		t.Fatal("BuildPrompt() should include prompt rules")
	}
}

func TestBuildAnswerPromptIncludesDraft(t *testing.T) {
	m := NewManager(1000, 0, 0)
	m.Add("tool", "file_read", "README contents")
	got := m.BuildAnswerPrompt("README를 요약해줘", "초안 요약")
	if !strings.Contains(got, "초안 요약") {
		t.Fatal("BuildAnswerPrompt() should include draft")
	}
	if !strings.Contains(got, "README contents") {
		t.Fatal("BuildAnswerPrompt() should include recent entries")
	}
}

func TestFitEntriesPreservesNewest(t *testing.T) {
	m := NewManager(1000, 0, 0)
	for i := 0; i < 10; i++ {
		m.Add("user", "", strings.Repeat("x", 20))
	}
	m.Add("user", "", "최신 메시지")

	got := m.BuildPrompt("질문", nil, nil, prompt.Set{})
	if !strings.Contains(got, "최신 메시지") {
		t.Fatal("BuildPrompt() should always include the newest entry")
	}
}

func TestBuildPromptRespectsBudget(t *testing.T) {
	budget := 300
	m := NewManager(budget, 0, 0)
	for i := 0; i < 5; i++ {
		m.Add("user", "", strings.Repeat("a", 100))
	}
	got := m.BuildPrompt("q", nil, nil, prompt.Set{})
	if len(got) > budget+100 { // 약간의 여유
		t.Fatalf("prompt length %d exceeds budget %d", len(got), budget)
	}
}
