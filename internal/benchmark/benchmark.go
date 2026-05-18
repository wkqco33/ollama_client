package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
)

type Case struct {
	Name           string   `json:"name"`
	Prompt         string   `json:"prompt"`
	ExpectContains []string `json:"expect_contains,omitempty"`
}

type Suite struct {
	Name  string `json:"name"`
	Cases []Case `json:"cases"`
}

type CaseResult struct {
	Name         string   `json:"name"`
	Model        string   `json:"model"`
	Prompt       string   `json:"prompt"`
	Response     string   `json:"response"`
	DurationMS   int64    `json:"duration_ms"`
	Success      bool     `json:"success"`
	MissingTerms []string `json:"missing_terms,omitempty"`
}

type Result struct {
	SuiteName  string       `json:"suite_name"`
	StartedAt  time.Time    `json:"started_at"`
	FinishedAt time.Time    `json:"finished_at"`
	Results    []CaseResult `json:"results"`
}

type ModelSummary struct {
	Model           string   `json:"model"`
	Total           int      `json:"total"`
	Successes       int      `json:"successes"`
	AverageDuration int64    `json:"average_duration_ms"`
	FailedCaseNames []string `json:"failed_case_names,omitempty"`
	SourceFiles     []string `json:"source_files,omitempty"`
}

type CompareReport struct {
	Summaries []ModelSummary `json:"summaries"`
}

type GateOptions struct {
	MinSuccessRate           float64 `json:"min_success_rate"`
	MaxAverageDurationMS     int64   `json:"max_average_duration_ms"`
	MaxAverageDurationRatio  float64 `json:"max_average_duration_ratio"`
	MinSuccessRateRegression float64 `json:"min_success_rate_regression"`
}

type GateReport struct {
	Passed          bool     `json:"passed"`
	SuccessRate     float64  `json:"success_rate"`
	AverageDuration int64    `json:"average_duration_ms"`
	BaselineRate    float64  `json:"baseline_success_rate,omitempty"`
	BaselineLatency int64    `json:"baseline_average_duration_ms,omitempty"`
	Reasons         []string `json:"reasons,omitempty"`
}

func LoadSuite(path string) (Suite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Suite{}, apperrors.New(apperrors.KindIO, "benchmark.LoadSuite", "벤치마크 파일을 읽지 못했습니다", err)
	}
	var suite Suite
	if err := json.Unmarshal(data, &suite); err != nil {
		return Suite{}, apperrors.New(apperrors.KindIO, "benchmark.LoadSuite", "벤치마크 파일 형식이 올바르지 않습니다", err)
	}
	return suite, nil
}

func SaveResult(dir string, result Result) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", apperrors.New(apperrors.KindIO, "benchmark.SaveResult", "벤치마크 디렉터리를 생성하지 못했습니다", err)
	}
	name := result.StartedAt.UTC().Format("20060102T150405") + ".json"
	path := filepath.Join(dir, name)
	payload, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", apperrors.New(apperrors.KindInternal, "benchmark.SaveResult", "벤치마크 결과를 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(path, append(payload, '\n'), 0o644); err != nil {
		return "", apperrors.New(apperrors.KindIO, "benchmark.SaveResult", "벤치마크 결과를 저장하지 못했습니다", err)
	}
	return path, nil
}

func LoadResult(path string) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, apperrors.New(apperrors.KindIO, "benchmark.LoadResult", "벤치마크 결과 파일을 읽지 못했습니다", err)
	}
	var result Result
	if err := json.Unmarshal(data, &result); err != nil {
		return Result{}, apperrors.New(apperrors.KindIO, "benchmark.LoadResult", "벤치마크 결과 파일 형식이 올바르지 않습니다", err)
	}
	return result, nil
}

func EvaluateContains(expect []string, response string) (bool, []string) {
	lower := strings.ToLower(response)
	missing := make([]string, 0)
	for _, term := range expect {
		if term == "" {
			continue
		}
		if !strings.Contains(lower, strings.ToLower(term)) {
			missing = append(missing, term)
		}
	}
	return len(missing) == 0, missing
}

func Compare(paths []string) (CompareReport, error) {
	summaryByModel := map[string]*ModelSummary{}
	for _, path := range paths {
		result, err := LoadResult(path)
		if err != nil {
			return CompareReport{}, err
		}
		for _, item := range result.Results {
			summary := summaryByModel[item.Model]
			if summary == nil {
				summary = &ModelSummary{Model: item.Model}
				summaryByModel[item.Model] = summary
			}
			summary.Total++
			summary.AverageDuration += item.DurationMS
			if item.Success {
				summary.Successes++
			} else {
				summary.FailedCaseNames = append(summary.FailedCaseNames, item.Name)
			}
			if !contains(summary.SourceFiles, path) {
				summary.SourceFiles = append(summary.SourceFiles, path)
			}
		}
	}

	report := CompareReport{Summaries: make([]ModelSummary, 0, len(summaryByModel))}
	for _, summary := range summaryByModel {
		if summary.Total > 0 {
			summary.AverageDuration /= int64(summary.Total)
		}
		sort.Strings(summary.FailedCaseNames)
		sort.Strings(summary.SourceFiles)
		report.Summaries = append(report.Summaries, *summary)
	}
	sort.Slice(report.Summaries, func(i, j int) bool {
		if report.Summaries[i].Successes == report.Summaries[j].Successes {
			return report.Summaries[i].Model < report.Summaries[j].Model
		}
		return report.Summaries[i].Successes > report.Summaries[j].Successes
	})
	return report, nil
}

func FormatCompare(report CompareReport) string {
	var b strings.Builder
	for _, item := range report.Summaries {
		fmt.Fprintf(&b, "- %s: %d/%d 성공, 평균 %dms", item.Model, item.Successes, item.Total, item.AverageDuration)
		if len(item.FailedCaseNames) > 0 {
			fmt.Fprintf(&b, ", 실패=%s", strings.Join(item.FailedCaseNames, ", "))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func Gate(candidatePaths []string, baselinePaths []string, opts GateOptions) (GateReport, error) {
	candidate, err := aggregate(candidatePaths)
	if err != nil {
		return GateReport{}, err
	}
	report := GateReport{
		Passed:          true,
		SuccessRate:     candidate.successRate,
		AverageDuration: candidate.averageDuration,
		Reasons:         []string{},
	}
	if opts.MinSuccessRate > 0 && candidate.successRate < opts.MinSuccessRate {
		report.Passed = false
		report.Reasons = append(report.Reasons, fmt.Sprintf("성공률 %.2f가 최소 기준 %.2f보다 낮습니다", candidate.successRate, opts.MinSuccessRate))
	}
	if opts.MaxAverageDurationMS > 0 && candidate.averageDuration > opts.MaxAverageDurationMS {
		report.Passed = false
		report.Reasons = append(report.Reasons, fmt.Sprintf("평균 지연 %dms가 최대 기준 %dms를 초과했습니다", candidate.averageDuration, opts.MaxAverageDurationMS))
	}
	if len(baselinePaths) > 0 {
		baseline, err := aggregate(baselinePaths)
		if err != nil {
			return GateReport{}, err
		}
		report.BaselineRate = baseline.successRate
		report.BaselineLatency = baseline.averageDuration
		if opts.MinSuccessRateRegression > 0 && candidate.successRate < baseline.successRate-opts.MinSuccessRateRegression {
			report.Passed = false
			report.Reasons = append(report.Reasons, fmt.Sprintf("성공률이 기준 대비 %.2f 이상 하락했습니다", opts.MinSuccessRateRegression))
		}
		if opts.MaxAverageDurationRatio > 0 && baseline.averageDuration > 0 {
			ratio := float64(candidate.averageDuration) / float64(baseline.averageDuration)
			if ratio > opts.MaxAverageDurationRatio {
				report.Passed = false
				report.Reasons = append(report.Reasons, fmt.Sprintf("평균 지연 배수 %.2f가 최대 허용 %.2f를 초과했습니다", ratio, opts.MaxAverageDurationRatio))
			}
		}
	}
	return report, nil
}

type aggregateResult struct {
	successRate     float64
	averageDuration int64
	total           int
}

func aggregate(paths []string) (aggregateResult, error) {
	var successes int
	var total int
	var duration int64
	for _, path := range paths {
		result, err := LoadResult(path)
		if err != nil {
			return aggregateResult{}, err
		}
		for _, item := range result.Results {
			total++
			duration += item.DurationMS
			if item.Success {
				successes++
			}
		}
	}
	if total == 0 {
		return aggregateResult{}, nil
	}
	return aggregateResult{
		successRate:     float64(successes) / float64(total),
		averageDuration: duration / int64(total),
		total:           total,
	}, nil
}
