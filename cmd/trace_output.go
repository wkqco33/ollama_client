package cmd

import (
	"fmt"
	"io"
	"strings"

	"ollama_client/internal/orchestrator"
)

func writeTraceSummary(w io.Writer, traces []orchestrator.Trace) error {
	_, err := fmt.Fprintln(w, formatTraceSummary(traces))
	return err
}

func formatTraceSummary(traces []orchestrator.Trace) string {
	lines := []string{"== trace =="}
	for _, trace := range traces {
		switch trace.Kind {
		case "model":
			lines = append(lines, formatModelTrace(trace))
		case "tool":
			lines = append(lines, formatToolTrace(trace))
		case "final":
			lines = append(lines, fmt.Sprintf("[%d] 최종 응답 생성", trace.Step))
		}
	}
	return strings.Join(lines, "\n")
}

func formatModelTrace(trace orchestrator.Trace) string {
	if trace.Tool != "" {
		line := fmt.Sprintf("[%d] 도구 선택: %s", trace.Step, trace.Tool)
		if trace.Reason != "" {
			line += " - " + trace.Reason
		}
		return line
	}
	if trace.Reason == "JSON 파싱 실패" {
		return fmt.Sprintf("[%d] 모델 응답 복구 실패", trace.Step)
	}
	if trace.Reason == "최종 응답 결정" {
		return fmt.Sprintf("[%d] 최종 응답 결정", trace.Step)
	}
	if trace.Reason != "" {
		return fmt.Sprintf("[%d] 모델 상태: %s", trace.Step, trace.Reason)
	}
	return fmt.Sprintf("[%d] 모델 응답", trace.Step)
}

func formatToolTrace(trace orchestrator.Trace) string {
	result := "성공"
	if strings.HasPrefix(trace.Content, "tool error:") {
		result = "실패"
	}
	line := fmt.Sprintf("[%d] 도구 실행: %s (%dms, %s)", trace.Step, trace.Tool, trace.DurationMS, result)
	if trace.Reason != "" {
		line += " - " + trace.Reason
	}
	return line
}
