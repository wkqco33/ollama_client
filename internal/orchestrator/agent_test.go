package orchestrator

import (
	"testing"

	"ollama_client/internal/summarizer"
	"ollama_client/internal/tools"
)

func TestParseActionExtractsJSONBlock(t *testing.T) {
	raw := "```json\n{\"type\":\"final\",\"message\":\"ok\"}\n```"
	act, err := parseAction(raw)
	if err != nil {
		t.Fatalf("parseAction() error = %v", err)
	}
	if act.Type != "final" || act.Message != "ok" {
		t.Fatalf("unexpected action: %#v", act)
	}
}

func TestSummarizeToolResultTruncates(t *testing.T) {
	raw := ""
	for i := 0; i < 40; i++ {
		raw += "line\n"
	}
	got := summarizer.Summarize("shell_run", tools.Result{Content: raw})
	if got == raw || got == "" {
		t.Fatal("Summarize() should shorten long content")
	}
}
