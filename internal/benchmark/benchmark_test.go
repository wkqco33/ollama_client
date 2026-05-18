package benchmark

import (
	"testing"
	"time"
)

func TestEvaluateContains(t *testing.T) {
	ok, missing := EvaluateContains([]string{"ollama", "cli"}, "this is ollama cli")
	if !ok || len(missing) != 0 {
		t.Fatalf("EvaluateContains() = (%v, %v), want success", ok, missing)
	}
}

func TestCompareAggregatesByModel(t *testing.T) {
	dir := t.TempDir()
	path, err := SaveResult(dir, Result{
		SuiteName:  "x",
		StartedAt:  nowForTest(),
		FinishedAt: nowForTest(),
		Results: []CaseResult{
			{Name: "a", Model: "m1", DurationMS: 10, Success: true},
			{Name: "b", Model: "m1", DurationMS: 20, Success: false},
		},
	})
	if err != nil {
		t.Fatalf("SaveResult() error = %v", err)
	}
	report, err := Compare([]string{path})
	if err != nil {
		t.Fatalf("Compare() error = %v", err)
	}
	if len(report.Summaries) != 1 || report.Summaries[0].Total != 2 {
		t.Fatalf("unexpected report: %#v", report)
	}
}

func TestGateFailsWhenSuccessRateTooLow(t *testing.T) {
	dir := t.TempDir()
	path, err := SaveResult(dir, Result{
		SuiteName:  "x",
		StartedAt:  nowForTest(),
		FinishedAt: nowForTest(),
		Results: []CaseResult{
			{Name: "a", Model: "m1", DurationMS: 10, Success: false},
		},
	})
	if err != nil {
		t.Fatalf("SaveResult() error = %v", err)
	}
	report, err := Gate([]string{path}, nil, GateOptions{MinSuccessRate: 1})
	if err != nil {
		t.Fatalf("Gate() error = %v", err)
	}
	if report.Passed {
		t.Fatalf("expected gate failure: %#v", report)
	}
}

func nowForTest() (tstamp time.Time) {
	return time.Unix(0, 0).UTC()
}
