package memory

import (
	"fmt"
	"strings"

	"ollama_client/internal/prompt"
	"ollama_client/internal/rag"
	"ollama_client/internal/tools"
)

type Entry struct {
	Role    string
	Name    string
	Content string
}

type Manager struct {
	summary     string
	entries     []Entry
	recentLimit int
	budget      int
}

func NewManager(budget int) *Manager {
	return &Manager{
		recentLimit: 6,
		budget:      budget,
	}
}

func (m *Manager) Add(role, name, content string) {
	m.entries = append(m.entries, Entry{
		Role:    role,
		Name:    name,
		Content: strings.TrimSpace(content),
	})
	m.compact()
}

func (m *Manager) Import(role, name, content string) {
	if strings.TrimSpace(content) == "" {
		return
	}
	m.entries = append(m.entries, Entry{
		Role:    role,
		Name:    name,
		Content: strings.TrimSpace(content),
	})
	m.compact()
}

func (m *Manager) BuildPrompt(userPrompt string, specs []tools.Spec, evidence []rag.Match, prompts prompt.Set) string {
	var b strings.Builder
	b.Grow(m.budget) // 예산만큼 미리 할당

	b.WriteString("너는 로컬 CLI 에이전트다.\n")
	if prompts.OrchestratorRules != "" {
		b.WriteString(prompts.OrchestratorRules)
		b.WriteString("\n\n")
	}

	if m.summary != "" {
		b.WriteString("요약 메모리:\n")
		b.WriteString(m.summary)
		b.WriteString("\n\n")
	}

	if len(evidence) > 0 {
		b.WriteString("RAG 근거:\n")
		for i := range evidence {
			match := &evidence[i]
			writeMatch(&b, i+1, match)
		}
		b.WriteString("\n")
	}

	if len(specs) > 0 {
		b.WriteString("사용 가능한 도구:\n")
		for i := range specs {
			spec := &specs[i]
			b.WriteString("- ")
			b.WriteString(spec.Name)
			b.WriteString(" (")
			b.WriteString(spec.Source)
			b.WriteString("): ")
			b.WriteString(spec.Description)
			b.WriteByte('\n')
		}
		b.WriteString("\n")
	}

	if len(m.entries) > 0 {
		b.WriteString("최근 대화/도구 로그:\n")
		for i := range m.entries {
			writeEntry(&b, &m.entries[i], 800)
		}
		b.WriteString("\n")
	}

	b.WriteString("현재 사용자 요청:\n")
	b.WriteString(userPrompt)

	prompt := b.String()
	if len(prompt) <= m.budget {
		return prompt
	}
	// 예산을 초과하는 경우 뒤쪽(최신 내용) 유지
	return prompt[len(prompt)-m.budget:]
}

func (m *Manager) BuildAnswerPrompt(userPrompt, draft string) string {
	var b strings.Builder
	b.Grow(m.budget)

	b.WriteString("너는 로컬 CLI 어시스턴트다.\n")
	b.WriteString("아래 메모리와 도구 결과를 바탕으로 최종 답변만 작성한다.\n")
	b.WriteString("추측하지 말고, 확인된 근거 중심으로 한국어로 간결하게 답한다.\n\n")

	if m.summary != "" {
		b.WriteString("요약 메모리:\n")
		b.WriteString(m.summary)
		b.WriteString("\n\n")
	}

	if len(m.entries) > 0 {
		b.WriteString("최근 대화/도구 로그:\n")
		for i := range m.entries {
			writeEntry(&b, &m.entries[i], 800)
		}
		b.WriteString("\n")
	}

	b.WriteString("현재 사용자 요청:\n")
	b.WriteString(userPrompt)
	b.WriteString("\n\n")

	draft = strings.TrimSpace(draft)
	if draft != "" {
		b.WriteString("답변 초안:\n")
		b.WriteString(draft)
		b.WriteString("\n\n")
	}

	b.WriteString("최종 답변:\n")
	answerPrompt := b.String()
	if len(answerPrompt) <= m.budget {
		return answerPrompt
	}
	return answerPrompt[len(answerPrompt)-m.budget:]
}

func (m *Manager) compact() {
	if len(m.entries) <= m.recentLimit {
		return
	}

	old := m.entries[:len(m.entries)-m.recentLimit]
	lines := make([]string, 0, len(old))
	for _, entry := range old {
		label := entry.Role
		if entry.Name != "" {
			label += "[" + entry.Name + "]"
		}
		lines = append(lines, fmt.Sprintf("- %s: %s", label, truncate(entry.Content, 160)))
	}
	summaryBlock := strings.Join(lines, "\n")
	if m.summary == "" {
		m.summary = summaryBlock
	} else {
		m.summary = truncate(m.summary+"\n"+summaryBlock, m.budget/2)
	}
	start := len(m.entries) - m.recentLimit
	copy(m.entries, m.entries[start:])
	m.entries = m.entries[:m.recentLimit]
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "...(truncated)"
}

func writeEntry(b *strings.Builder, entry *Entry, maxContent int) {
	b.WriteString(entry.Role)
	if entry.Name != "" {
		b.WriteByte('[')
		b.WriteString(entry.Name)
		b.WriteByte(']')
	}
	b.WriteString(": ")
	b.WriteString(truncate(entry.Content, maxContent))
	b.WriteByte('\n')
}

func writeMatch(b *strings.Builder, index int, match *rag.Match) {
	fmt.Fprintf(b, "[%d] %s:%d-%d kind=%s score=%d\n%s\n", index, match.Path, match.StartLine, match.EndLine, match.Kind, match.Score, truncate(match.Content, 500))
}
