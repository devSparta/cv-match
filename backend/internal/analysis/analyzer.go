package analysis

import (
	"context"
	"time"
)

type AnalysisResult struct {
	Score int `json:"score"`
}

type Analyzer interface {
	Analyze(ctx context.Context, resumeText string, vacancyText string) (AnalysisResult, error)
	Source() string
}

type StubAnalyzer struct {
	Delay time.Duration
}

func (a *StubAnalyzer) Source() string {
	return "stub-v1"
}

func (a *StubAnalyzer) Analyze(ctx context.Context, resumeText string, vacancyText string) (AnalysisResult, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisResult{}, err
	}

	timer := time.NewTimer(a.Delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		return AnalysisResult{
			Score: 50,
		}, nil
	case <-ctx.Done():
		return AnalysisResult{}, ctx.Err()
	}
}
