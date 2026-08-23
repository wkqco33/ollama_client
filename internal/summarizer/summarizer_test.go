package summarizer

import (
	"strings"
	"testing"

	"ollama_client/internal/tools"
)

func TestSummarizeEmptyContent(t *testing.T) {
	if got := Summarize("shell_run", tools.Result{}); got != "" {
		t.Errorf("빈 결과는 빈 문자열이어야 함, got %q", got)
	}
}

func TestSummarizeFileReadKeepsShortContent(t *testing.T) {
	got := Summarize("file_read", tools.Result{
		Content: "line1\nline2",
		Meta:    map[string]any{"path": "a.go"},
	})
	if !strings.Contains(got, "file a.go") {
		t.Errorf("파일 경로 접두사가 없음: %q", got)
	}
	if !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
		t.Errorf("짧은 내용은 그대로 유지되어야 함: %q", got)
	}
}

func TestSummarizeFileReadTruncatesLongContent(t *testing.T) {
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = "line"
	}
	got := Summarize("file_read", tools.Result{Content: strings.Join(lines, "\n")})
	if got == strings.Join(lines, "\n") {
		t.Fatal("긴 파일 내용은 절삭되어야 함")
	}
	if !strings.Contains(got, "...(truncated)") {
		t.Errorf("절삭 마커가 없음: %q", got)
	}
}

func TestSummarizeShellRunUsesHeadTail(t *testing.T) {
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = "line"
	}
	got := Summarize("shell_run", tools.Result{Content: strings.Join(lines, "\n")})
	if !strings.Contains(got, "...(truncated)") {
		t.Errorf("shell output은 head/tail로 잘려야 함: %q", got)
	}
}

func TestSummarizeFileEditKeepsContent(t *testing.T) {
	got := Summarize("file_edit", tools.Result{Content: "저장 완료"})
	if got != "저장 완료" {
		t.Errorf("file_edit은 그대로 반환해야 함, got %q", got)
	}
}

func TestSummarizeFindLimitsLines(t *testing.T) {
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = "p"
	}
	got := Summarize("file_find", tools.Result{Content: strings.Join(lines, "\n")})
	if strings.Count(got, "\n") > 21 {
		t.Errorf("find 결과는 20줄 + 접두사로 제한되어야 함, 줄 수=%d", strings.Count(got, "\n"))
	}
}
