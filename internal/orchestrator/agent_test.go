package orchestrator

import (
	"strings"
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

func TestParseActionWithTrailingText(t *testing.T) {
	raw := `{"type":"final","message":"result"} **DONE**`
	act, err := parseAction(raw)
	if err != nil {
		t.Fatalf("parseAction() should succeed with trailing text, got error: %v", err)
	}
	if act.Type != "final" || act.Message != "result" {
		t.Fatalf("unexpected action: %#v", act)
	}
}

func TestParseActionWithDuplicateKeys(t *testing.T) {
	// Go json.Unmarshal은 마지막 키를 취하지만, 우리 로직은 final을 우선 추출해야 함
	raw := `{"type":"final","message":"answer","type":"tool","tool":"read"}`
	act, err := parseAction(raw)
	if err != nil {
		t.Fatalf("parseAction() error = %v", err)
	}
	if act.Type != "final" || act.Message != "answer" {
		t.Fatalf("expected final answer even if tool key follows, got: %#v", act)
	}
}

func TestParseActionWithTruncation(t *testing.T) {
	// 닫는 따옴표와 중괄호가 없는 잘린 JSON
	raw := `{"type":"final","message":"this is a long summary that was truncated`
	act, err := parseAction(raw)
	if err != nil {
		t.Fatalf("parseAction() should recover truncated final message, got error: %v", err)
	}
	if act.Type != "final" || !strings.Contains(act.Message, "truncated") {
		t.Fatalf("failed to recover truncated message: %#v", act)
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
