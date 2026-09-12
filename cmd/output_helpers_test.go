package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/orchestrator"
)

func TestWriteJSONProducesMachineReadableOutput(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSON(&buf, map[string]any{"version": "1.2.3", "commit": "abc"}); err != nil {
		t.Fatalf("writeJSON() error = %v", err)
	}

	var decoded map[string]string
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("출력이 유효한 JSON이 아닙니다: %v (%q)", err, buf.String())
	}
	if decoded["version"] != "1.2.3" {
		t.Errorf("version = %q, want 1.2.3", decoded["version"])
	}
}

func TestWriteJSONRejectsUnserializableValue(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSON(&buf, func() {}); err == nil {
		t.Fatal("직렬화할 수 없는 값은 오류를 반환해야 합니다")
	}
}

func TestWriteUsageStatsUnlessQuiet(t *testing.T) {
	usage := orchestrator.UsageMetrics{PromptTokens: 10, EvalTokens: 20, TotalTokens: 30, DurationMS: 5}

	// --quiet이면 아무것도 쓰지 않는다.
	var quietOut, quietErr bytes.Buffer
	quietCtx := &wcli.Context{Context: withWriters(context.Background(), &quietOut, &quietErr)}
	quietRuntime := &app.Runtime{Quiet: true}
	if err := writeUsageStatsUnlessQuiet(quietCtx, quietRuntime, usage, true); err != nil {
		t.Fatalf("writeUsageStatsUnlessQuiet(quiet) error = %v", err)
	}
	if quietErr.Len() != 0 {
		t.Fatalf("--quiet인데 통계가 출력됐습니다: %q", quietErr.String())
	}

	// 기본값에서는 stderr로 통계를 출력한다.
	var out, errOut bytes.Buffer
	ctx := &wcli.Context{Context: withWriters(context.Background(), &out, &errOut)}
	runtime := &app.Runtime{}
	if err := writeUsageStatsUnlessQuiet(ctx, runtime, usage, true); err != nil {
		t.Fatalf("writeUsageStatsUnlessQuiet() error = %v", err)
	}
	if !strings.Contains(errOut.String(), "[Stats]") {
		t.Fatalf("통계가 stderr에 없습니다: %q", errOut.String())
	}
	if out.Len() != 0 {
		t.Fatalf("통계가 stdout으로 나갔습니다: %q", out.String())
	}
}

func TestPresetEntriesMarksSource(t *testing.T) {
	user := map[string]string{
		"explain":  "사용자 설명 프리셋",
		"my-extra": "추가 프리셋",
	}

	entries := presetEntries(user)
	byName := make(map[string]presetEntry, len(entries))
	for _, entry := range entries {
		byName[entry.Name] = entry
	}

	if got := byName["explain"]; got.Source != "user" || got.System != "사용자 설명 프리셋" {
		t.Errorf("explain 항목 = %+v, want user 소스", got)
	}
	if got := byName["my-extra"]; got.Source != "user" {
		t.Errorf("my-extra 항목 = %+v, want user 소스", got)
	}
	if got, ok := byName["review"]; !ok || got.Source != "builtin" {
		t.Errorf("review 내장 프리셋이 없습니다: %+v", got)
	}
	// 사용자 프리셋이 덮어쓴 내장 프리셋은 중복 계산하지 않는다.
	unique := make(map[string]bool)
	for name := range builtinPresets {
		if _, overridden := user[name]; !overridden {
			unique[name] = true
		}
	}
	for name := range user {
		unique[name] = true
	}
	if len(entries) != len(unique) {
		t.Errorf("항목 수 = %d, want %d", len(entries), len(unique))
	}
}
