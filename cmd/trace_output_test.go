package cmd

import (
	"strings"
	"testing"

	"ollama_client/internal/orchestrator"
)

func TestFormatTraceSummary(t *testing.T) {
	got := formatTraceSummary([]orchestrator.Trace{
		{Step: 1, Kind: "model", Tool: "file_read", Reason: "README 확인"},
		{Step: 1, Kind: "tool", Tool: "file_read", DurationMS: 12, Content: "ok"},
		{Step: 2, Kind: "model", Reason: "최종 응답 결정"},
		{Step: 2, Kind: "final"},
	})
	for _, want := range []string{
		"[1] 도구 선택: file_read - README 확인",
		"[1] 도구 실행: file_read (12ms, 성공)",
		"[2] 최종 응답 결정",
		"[2] 최종 응답 생성",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatTraceSummary() missing %q in %q", want, got)
		}
	}
}
