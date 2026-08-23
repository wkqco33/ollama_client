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

// TestBuildPromptRespectsBudget: fitEntries는 도구 결과가 완전히 버려져 무한 루프에
// 빠지는 것을 막기 위해 최소 3000자 여유를 보장한다. 따라서 예산은 그 하한 위에서
// 실제로 잘라내는지를 검증한다.
func TestBuildPromptRespectsBudget(t *testing.T) {
	budget := 6000
	m := NewManager(budget, 0, 0)
	// 각 엔트리가 예산을 초과하는 큰 값 → fitEntries가 절삭을 트리거해야 한다.
	for i := 0; i < 5; i++ {
		m.Add("user", "", strings.Repeat("a", 1500))
	}
	got := m.BuildPrompt("q", nil, nil, prompt.Set{})
	if len(got) > budget+100 { // 약간의 여유
		t.Fatalf("prompt length %d exceeds budget %d", len(got), budget)
	}
}

// TestBuildPromptBudgetBelowFloorKeepsToolResults: 3000자 하한 때문에 낮은 예산에서는
// 시스템 프롬프트/도구 결과가 유지되어야 한다(절삭 안 되는 의도적 동작).
func TestBuildPromptBudgetBelowFloorKeepsContent(t *testing.T) {
	m := NewManager(300, 0, 0)
	for i := 0; i < 5; i++ {
		m.Add("user", "", strings.Repeat("a", 100))
	}
	got := m.BuildPrompt("q", nil, nil, prompt.Set{})
	if !strings.Contains(got, strings.Repeat("a", 100)) {
		t.Fatal("3000자 하한으로 인해 내용이 유지되어야 함")
	}
}
