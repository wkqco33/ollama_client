package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ollama_client/internal/app"
	"ollama_client/internal/config"
	"ollama_client/internal/orchestrator"
	"ollama_client/internal/session"
	"ollama_client/internal/tools"
)

// ─── format_helpers: parseFormatFlags ─────────────────────────────────────────

func TestParseFormatFlags_JSON(t *testing.T) {
	v, err := parseFormatFlags("json", "")
	if err != nil {
		t.Fatalf("parseFormatFlags() error = %v", err)
	}
	if v != "json" {
		t.Errorf("json format = %v, want json", v)
	}
}

func TestParseFormatFlags_Empty(t *testing.T) {
	v, err := parseFormatFlags("", "")
	if err != nil {
		t.Fatalf("parseFormatFlags() error = %v", err)
	}
	if v != nil {
		t.Errorf("빈 format은 nil이어야 함, got %v", v)
	}
}

func TestParseFormatFlags_Schema(t *testing.T) {
	p := filepath.Join(t.TempDir(), "schema.json")
	if err := os.WriteFile(p, []byte(`{"type":"object"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := parseFormatFlags("", p)
	if err != nil {
		t.Fatalf("parseFormatFlags() error = %v", err)
	}
	m, ok := v.(map[string]any)
	if !ok || m["type"] != "object" {
		t.Errorf("스키마가 map으로 반환되어야 함: %v", v)
	}
}

func TestParseFormatFlags_SchemaInvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "schema.json")
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseFormatFlags("", p); err == nil {
		t.Fatal("잘못된 스키마 JSON은 오류를 반환해야 함")
	}
}

func TestParseFormatFlags_SchemaMissing(t *testing.T) {
	if _, err := parseFormatFlags("", filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("없는 스키마 파일은 오류를 반환해야 함")
	}
}

// ─── output_helpers: writeUsageStats ──────────────────────────────────────────

func TestWriteUsageStats(t *testing.T) {
	var buf bytes.Buffer
	err := writeUsageStats(&buf, orchestrator.UsageMetrics{PromptTokens: 1, EvalTokens: 2, TotalTokens: 3, DurationMS: 400}, 100, false)
	if err != nil {
		t.Fatalf("writeUsageStats() error = %v", err)
	}
	if !strings.Contains(buf.String(), "Prompt: 1") || !strings.Contains(buf.String(), "Max: 100") || !strings.Contains(buf.String(), "400ms") {
		t.Errorf("출력 불일치: %q", buf.String())
	}
	if strings.HasPrefix(buf.String(), "\n") {
		t.Errorf("leadingBlank=false면 앞줄 없어야 함: %q", buf.String())
	}
}

func TestWriteUsageStats_LeadingBlank(t *testing.T) {
	var buf bytes.Buffer
	if err := writeUsageStats(&buf, orchestrator.UsageMetrics{}, 0, true); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), "\n") {
		t.Errorf("leadingBlank=true면 앞줄 있어야 함: %q", buf.String())
	}
}

// ─── trace_output 포맷터 ─────────────────────────────────────────────────────

func TestFormatModelTrace_Variants(t *testing.T) {
	cases := []struct {
		in   orchestrator.Trace
		want string
	}{
		{orchestrator.Trace{Step: 1, Kind: "model", Tool: "file_read", Reason: "왜"}, "[1] 도구 선택: file_read - 왜"},
		{orchestrator.Trace{Step: 1, Kind: "model", Reason: "JSON 파싱 실패"}, "[1] 모델 응답 복구 실패"},
		{orchestrator.Trace{Step: 2, Kind: "model", Reason: "최종 응답 결정"}, "[2] 최종 응답 결정"},
		{orchestrator.Trace{Step: 3, Kind: "model", Reason: "기타"}, "[3] 모델 상태: 기타"},
		{orchestrator.Trace{Step: 4, Kind: "model"}, "[4] 모델 응답"},
	}
	for _, c := range cases {
		if got := formatModelTrace(c.in); got != c.want {
			t.Errorf("formatModelTrace(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatToolTrace_Failure(t *testing.T) {
	got := formatToolTrace(orchestrator.Trace{Step: 1, Kind: "tool", Tool: "x", DurationMS: 5, Content: "tool error: boom"})
	if !strings.Contains(got, "실패") {
		t.Errorf("tool error는 실패로 표시되어야 함: %q", got)
	}
}

// ─── preset: previewPrompt ────────────────────────────────────────────────────

func TestPreviewPrompt(t *testing.T) {
	if previewPrompt("short") != "short" {
		t.Error("짧은 프롬프트는 그대로여야 함")
	}
	if got := previewPrompt(strings.Repeat("a", 80)); len(got) != 63 {
		t.Errorf("길이 = %d, want 63 (60+...)", len(got))
	}
	if strings.Contains(previewPrompt("a\nb"), "\n") {
		t.Error("개행은 공백으로 치환되어야 함")
	}
}

// ─── batch: loadBatchPrompts ──────────────────────────────────────────────────

func TestLoadBatchPrompts_Lines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "batch.txt")
	if err := os.WriteFile(p, []byte("first\n\n# comment\nsecond\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadBatchPrompts(p, false)
	if err != nil {
		t.Fatalf("loadBatchPrompts() error = %v", err)
	}
	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Errorf("loadBatchPrompts() = %v", got)
	}
}

func TestLoadBatchPrompts_JSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "batch.json")
	if err := os.WriteFile(p, []byte(`["one", "  ", "two"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadBatchPrompts(p, true)
	if err != nil {
		t.Fatalf("loadBatchPrompts() error = %v", err)
	}
	if len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Errorf("loadBatchPrompts(json) = %v", got)
	}
}

func TestLoadBatchPrompts_JSONInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "batch.json")
	if err := os.WriteFile(p, []byte(`{broken`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadBatchPrompts(p, true); err == nil {
		t.Fatal("잘못된 JSON은 오류를 반환해야 함")
	}
}

// ─── gen: stripCodeFence ──────────────────────────────────────────────────────

func TestStripCodeFence(t *testing.T) {
	if got := stripCodeFence("```go\ncode\n```"); got != "code" {
		t.Errorf("stripCodeFence() = %q, want code", got)
	}
	if got := stripCodeFence("plain text"); got != "plain text" {
		t.Errorf("펜스 없는 입력은 그대로: %q", got)
	}
	if got := stripCodeFence("```"); got != "```" {
		t.Errorf("단일 라인은 그대로: %q", got)
	}
}

// ─── model: formatBytes ───────────────────────────────────────────────────────

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{1 << 30, "1.0 GB"},
		{1 << 20, "1 MB"},
		{1 << 21, "2 MB"},
		{500, "500 B"},
	}
	for _, c := range cases {
		if got := formatBytes(c.in); got != c.want {
			t.Errorf("formatBytes(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

// ─── clean: resolveCleanTargets / executeClean ────────────────────────────────

func TestResolveCleanTargets(t *testing.T) {
	cfg := config.Default()
	cfg.Path = t.TempDir()

	def := resolveCleanTargets(cleanOptions{}, cfg)
	if len(def) != 2 { // MCP + RAG 기본
		t.Errorf("기본 클린 대상 = %d, want 2", len(def))
	}

	all := resolveCleanTargets(cleanOptions{All: true}, cfg)
	if len(all) != 3 { // MCP + RAG + Sessions
		t.Errorf("All 클린 대상 = %d, want 3", len(all))
	}

	ses := resolveCleanTargets(cleanOptions{Sessions: true}, cfg)
	if len(ses) != 1 || !ses[0].isDir {
		t.Errorf("Sessions 클린 대상 = %+v", ses)
	}
}

func TestExecuteClean_RemovesFile(t *testing.T) {
	cfg := config.Default()
	cfg.Path = t.TempDir()
	targets := resolveCleanTargets(cleanOptions{RAG: true}, cfg)
	// RAG 인덱스 파일 생성
	if err := os.WriteFile(targets[0].path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := executeClean(os.Stderr, targets); err != nil {
		t.Fatalf("executeClean() error = %v", err)
	}
	if _, err := os.Stat(targets[0].path); !os.IsNotExist(err) {
		t.Error("클린 후 파일이 삭제되어야 함")
	}
}

// ─── session: collectTraces / lastPrompt ──────────────────────────────────────

func TestCollectTraces(t *testing.T) {
	raw, _ := json.Marshal([]orchestrator.Trace{{Step: 1, Kind: "tool", Tool: "x"}})
	record := session.Record{
		Messages: []session.Message{
			{Role: "assistant", Meta: map[string]any{"traces": json.RawMessage(raw)}},
		},
	}
	traces := collectTraces(record)
	if len(traces) != 1 || traces[0].Tool != "x" {
		t.Errorf("collectTraces() = %+v", traces)
	}
}

func TestLastPrompt(t *testing.T) {
	record := session.Record{
		Messages: []session.Message{
			{Role: "assistant", Content: "답변"},
			{Role: "user", Content: "질문"},
		},
	}
	if lastPrompt(record) != "질문" {
		t.Errorf("lastPrompt() = %q, want 질문", lastPrompt(record))
	}
	if lastPrompt(session.Record{}) != "" {
		t.Error("메시지가 없으면 빈 문자열")
	}
}

// ─── command_runtime: prependAgentMD / requireModel ──────────────────────────

func TestPrependAgentMD(t *testing.T) {
	if prependAgentMD("", "sys") != "sys" {
		t.Error("빈 agentMD는 그대로")
	}
	if prependAgentMD("AGENT", "sys") != "AGENT\n\n---\n\nsys" {
		t.Errorf("prependAgentMD() = %q", prependAgentMD("AGENT", "sys"))
	}
}

func TestRequireModel(t *testing.T) {
	if err := requireModel(nil, "op"); err == nil {
		t.Error("nil runtime은 오류")
	}
	rt := &app.Runtime{Config: config.Config{Model: ""}}
	if err := requireModel(rt, "op"); err == nil {
		t.Error("빈 모델은 오류")
	}
	rt.Config.Model = "llama3.2"
	if err := requireModel(rt, "op"); err != nil {
		t.Errorf("모델 있으면 nil, got %v", err)
	}
}

// ─── root: smallTemp ──────────────────────────────────────────────────────────

func TestSmallTemp(t *testing.T) {
	if smallTemp(map[string]any{"temperature": 0.7}) != 0.7 {
		t.Error("temperature를 반환해야 함")
	}
	if smallTemp(map[string]any{}) != 0 {
		t.Error("누락 시 0이어야 함")
	}
	if smallTemp(map[string]any{"temperature": "hot"}) != 0 {
		t.Error("비 float64는 0이어야 함")
	}
}

// ─── slash: slashPrintTools ───────────────────────────────────────────────────

func TestSlashPrintTools(t *testing.T) {
	var buf bytes.Buffer
	slashPrintTools(&buf, nil)
	if !strings.Contains(buf.String(), "등록된 도구가 없습니다") {
		t.Errorf("빈 목록 메시지 누락: %q", buf.String())
	}

	buf.Reset()
	slashPrintTools(&buf, []tools.Spec{{Name: "file_read", Description: "read"}})
	if !strings.Contains(buf.String(), "file_read") || !strings.Contains(buf.String(), "활성 도구 (1개)") {
		t.Errorf("도구 목록 출력 불일치: %q", buf.String())
	}
}

// ─── chat: resolvePrompt ──────────────────────────────────────────────────────

func TestResolvePrompt_FromArgs(t *testing.T) {
	got, err := resolvePrompt([]string{"안녕", "하세요"}, nil)
	if err != nil {
		t.Fatalf("resolvePrompt() error = %v", err)
	}
	if got != "안녕 하세요" {
		t.Errorf("resolvePrompt() = %q", got)
	}
}
