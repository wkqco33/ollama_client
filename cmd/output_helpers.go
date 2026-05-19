package cmd

import (
	"fmt"
	"io"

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
