package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/wkqco33/wcli"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/orchestrator"
)

func writeUsageStats(w io.Writer, usage orchestrator.UsageMetrics, maxBudget int, leadingBlank bool) error {
	format := "[Stats] Prompt: %d, Eval: %d, Total: %d, Max: %d, Time: %dms\n"
	if leadingBlank {
		format = "\n" + format
	}
	_, err := fmt.Fprintf(w, format, usage.PromptTokens, usage.EvalTokens, usage.TotalTokens, maxBudget, usage.DurationMS)
	return err
}

// writeUsageStatsUnlessQuiet은 --quiet이면 사용량 통계를 생략한다.
func writeUsageStatsUnlessQuiet(ctx *wcli.Context, runtime *app.Runtime, usage orchestrator.UsageMetrics, leadingBlank bool) error {
	if runtime.Quiet {
		return nil
	}
	return writeUsageStats(errWriter(ctx), usage, runtime.Config.ContextCharBudget, leadingBlank)
}

// writeJSON은 값을 기계 판독용 JSON으로 출력한다(--json).
func writeJSON(w io.Writer, value any) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "cmd.writeJSON", "JSON 직렬화에 실패했습니다", err)
	}

	if _, err := fmt.Fprintf(w, "%s\n", payload); err != nil {
		return apperrors.New(apperrors.KindIO, "cmd.writeJSON", "결과를 출력하지 못했습니다", err)
	}
	return nil
}
