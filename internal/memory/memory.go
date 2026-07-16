package memory

import (
	"fmt"
	"sort"
	"strings"
	"time"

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
	maxTools    int
}

func NewManager(budget, maxTools, recentLimit int) *Manager {
	if recentLimit <= 0 {
		recentLimit = 40
	}
	return &Manager{
		recentLimit: recentLimit,
		budget:      budget,
		maxTools:    maxTools,
	}
}

func (m *Manager) Add(role, name, content string) {
	m.entries = append(m.entries, Entry{
		Role:    role,
		Name:    name,
		Content: prompt.MinimizeText(content),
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
		Content: prompt.MinimizeText(content),
	})
	m.compact()
}

func (m *Manager) BuildPrompt(userPrompt string, specs []tools.Spec, evidence []rag.Match, prompts prompt.Set) string {
	fixed := m.buildFixed(userPrompt, specs, evidence, prompts)
	footer := "현재 사용자 요청:\n" + userPrompt
	if m.hasToolResult() {
		footer += "\n(도구 결과가 위에 있음. 반드시 final 응답 작성)"
	}

	entries := m.fitEntries(m.budget - len(fixed) - len(footer) - 50)

	var b strings.Builder
	b.Grow(m.budget)
	b.WriteString(fixed)
	if len(entries) > 0 {
		b.WriteString("최근 대화/도구 로그:\n")
		for i := range entries {
			writeEntry(&b, &entries[i])
		}
		b.WriteString("\n")
	}
	b.WriteString(footer)
	return b.String()
}

func (m *Manager) hasToolResult() bool {
	for i := range m.entries {
		if m.entries[i].Role == "tool" {
			return true
		}
	}
	return false
}

func (m *Manager) BuildAnswerPrompt(userPrompt, draft string) string {
	var header strings.Builder
	header.WriteString("너는 로컬 CLI 어시스턴트다.\n")
	header.WriteString(fmt.Sprintf("현재 일시: %s\n", time.Now().Format("2006-01-02 15:04:05 Monday")))
	header.WriteString("아래 메모리와 도구 결과를 바탕으로 최종 답변만 작성한다.\n")
	header.WriteString("추측하지 말고, 확인된 근거 중심으로 한국어로 간결하게 답한다.\n\n")
	if m.summary != "" {
		header.WriteString("요약 메모리:\n")
		header.WriteString(m.summary)
		header.WriteString("\n\n")
	}

	var footer strings.Builder
	footer.WriteString("현재 사용자 요청:\n")
	footer.WriteString(userPrompt)
	footer.WriteString("\n\n")
	if draft = strings.TrimSpace(draft); draft != "" {
		footer.WriteString("답변 초안:\n")
		footer.WriteString(draft)
		footer.WriteString("\n\n")
	}
	footer.WriteString("최종 답변:\n")

	entries := m.fitEntries(m.budget - header.Len() - footer.Len() - 50)

	var b strings.Builder
	b.Grow(m.budget)
	b.WriteString(header.String())
	if len(entries) > 0 {
		b.WriteString("최근 대화/도구 로그:\n")
		for i := range entries {
			writeEntry(&b, &entries[i])
		}
		b.WriteString("\n")
	}
	b.WriteString(footer.String())
	return b.String()
}

// buildFixed는 시스템 프롬프트, summary, RAG, 도구 목록 등 고정 섹션을 빌드한다.
func (m *Manager) buildFixed(userPrompt string, specs []tools.Spec, evidence []rag.Match, prompts prompt.Set) string {
	var b strings.Builder
	b.WriteString("너는 로컬 CLI 에이전트다.\n")
	b.WriteString(fmt.Sprintf("현재 일시: %s\n", time.Now().Format("2006-01-02 15:04:05 Monday")))
	if prompts.OrchestratorRules != "" {
		b.WriteString(prompts.OrchestratorRules)
		b.WriteString("\n\n")
	}
	if len(specs) > 0 {
		if m.maxTools > 0 && len(specs) > m.maxTools {
			specs = rankByRelevance(userPrompt, specs, m.maxTools)
		}
		b.WriteString("사용 가능한 도구:\n")
		for i := range specs {
			spec := &specs[i]
			b.WriteString("- ")
			b.WriteString(spec.Name)
			b.WriteString(": ")
			desc := spec.Description
			if len([]rune(desc)) > 60 {
				desc = string([]rune(desc)[:60]) + "…"
			}
			b.WriteString(desc)
			b.WriteString(" 예:")
			b.WriteString(buildArgExample(spec.Name, spec.InputSchema))
			b.WriteByte('\n')
		}
		b.WriteString("\n")
	}
	if m.summary != "" {
		b.WriteString("요약 메모리:\n")
		b.WriteString(m.summary)
		b.WriteString("\n\n")
	}
	if len(evidence) > 0 {
		b.WriteString("RAG 근거:\n")
		for i := range evidence {
			writeMatch(&b, i+1, &evidence[i])
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (m *Manager) fitEntries(remaining int) []Entry {
	if len(m.entries) == 0 {
		return nil
	}
	// 도구 설명 등으로 인해 예산이 초과하더라도 최근 도구 실행 결과 등 핵심 맥락이
	// 완전히 버려져 무한 루프에 빠지는 것을 방지하기 위해 최소 3000자의 여유를 보장합니다.
	if remaining < 3000 {
		remaining = 3000
	}
	result := make([]Entry, 0, len(m.entries))
	for i := len(m.entries) - 1; i >= 0; i-- {
		e := m.entries[i]

		// 너무 긴 대화나 도구 결과는 예산 확보를 위해 중간 절삭 적용
		if len(e.Content) > 1500 {
			e.Content = prompt.LimitTextMiddleTruncate(e.Content, 1000)
		}

		size := len(e.Role) + len(e.Name) + len(e.Content) + 10
		if remaining-size < 0 {
			// 남은 예산이 최소 수준 이상이면 더 압축하여 넣기 시도
			if remaining > 300 {
				e.Content = prompt.LimitTextMiddleTruncate(e.Content, remaining-50)
				size = len(e.Role) + len(e.Name) + len(e.Content) + 10
				if remaining-size >= 0 {
					remaining -= size
					result = append(result, e)
				}
			}
			break
		}
		remaining -= size
		result = append(result, e)
	}
	// 역순 복원 (오래된 것 먼저)
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result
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
		lines = append(lines, fmt.Sprintf("- %s: %s", label, truncate(entry.Content, 400)))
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

// buildArgExample은 도구의 인자를 JSON 예시 형태로 반환한다.
// required 인자를 먼저 포함하고, optional 인자도 최대 2개까지 힌트용으로 추가한다.
// 출력: {"type":"tool","tool":"file_read","arguments":{"path":"값"}}
func buildArgExample(toolName string, schema map[string]any) string {
	props, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)

	requiredSet := map[string]bool{}
	for _, r := range required {
		if k, ok := r.(string); ok {
			requiredSet[k] = true
		}
	}

	parts := make([]string, 0, len(required)+2)
	for _, r := range required {
		key, ok := r.(string)
		if !ok {
			continue
		}
		parts = append(parts, fmt.Sprintf(`%q:%s`, key, inferExampleValue(props, key)))
	}

	optCount := 0
	for k := range props {
		if requiredSet[k] || optCount >= 2 {
			continue
		}
		parts = append(parts, fmt.Sprintf(`%q:%s`, k, inferExampleValue(props, k)))
		optCount++
	}

	return fmt.Sprintf(`{"type":"tool","tool":%q,"arguments":{%s}}`, toolName, strings.Join(parts, ","))
}

// inferExampleValue는 JSON Schema property에서 예시 값을 추론한다.
func inferExampleValue(props map[string]any, key string) string {
	if props == nil {
		return `"값"`
	}
	prop, _ := props[key].(map[string]any)
	switch prop["type"] {
	case "integer", "number":
		return "0"
	case "boolean":
		return "false"
	}
	if desc, _ := prop["description"].(string); strings.Contains(desc, "YYYYMMDD") {
		return `"20250520"`
	}
	return `"값"`
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "...(truncated)"
}

func writeEntry(b *strings.Builder, entry *Entry) {
	b.WriteString(entry.Role)
	if entry.Name != "" {
		b.WriteByte('[')
		b.WriteString(entry.Name)
		b.WriteByte(']')
	}
	b.WriteString(": ")
	b.WriteString(entry.Content)
	b.WriteByte('\n')
}

func writeMatch(b *strings.Builder, index int, match *rag.Match) {
	fmt.Fprintf(b, "[%d] %s:%d-%d kind=%s score=%d\n%s\n", index, match.Path, match.StartLine, match.EndLine, match.Kind, match.Score, truncate(match.Content, 500))
}

// rankByRelevance는 userPrompt 키워드 겹침 점수 기준으로 specs를 정렬 후 상위 n개를 반환한다.
func rankByRelevance(userPrompt string, specs []tools.Spec, n int) []tools.Spec {
	tokens := tokenize(userPrompt)
	type scored struct {
		spec  tools.Spec
		score int
	}
	ss := make([]scored, len(specs))
	for i, spec := range specs {
		combined := strings.ToLower(spec.Name + " " + spec.Description)
		s := 0
		for _, tok := range tokens {
			if strings.Contains(combined, tok) {
				s++
			}
		}
		ss[i] = scored{spec, s}
	}
	sort.SliceStable(ss, func(i, j int) bool {
		return ss[i].score > ss[j].score
	})
	result := make([]tools.Spec, n)
	for i := range result {
		result[i] = ss[i].spec
	}
	return result
}

func tokenize(s string) []string {
	s = strings.ToLower(s)
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == '.' || r == ':' || r == '/' || r == '_' || r == '-'
	})
	result := fields[:0]
	for _, f := range fields {
		if len([]rune(f)) >= 2 {
			result = append(result, f)
		}
	}
	return result
}
