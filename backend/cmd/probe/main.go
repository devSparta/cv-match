package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"edu.local/backend/internal/analysis"
)

func main() {
	ds := flag.Bool("ds", false, "POST synthetic control input to configured DS")
	flag.Parse()

	if *ds {
		os.Exit(probeScore())
	}

	os.Exit(probeHealth())
}

func probeScore() int {
	base := strings.TrimSpace(os.Getenv("DS_BASE_URL"))
	if base == "" {
		fmt.Println("probe=missing_configuration")
		return 1
	}

	analyzer, err := analysis.NewHTTPAnalyzer(base, os.Getenv("DS_TIMEOUT"), "probe")
	if err != nil {
		fmt.Println("probe=invalid_configuration")
		return 1
	}

	result, err := analyzer.Analyze(context.Background(), "Go PostgreSQL", "Go PostgreSQL Docker")
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Println("probe=score_timeout")
		return 1
	case err != nil:
		fmt.Printf("probe=score_failed reason=%q\n", err.Error())
		return 1
	case result.Score != 100:
		fmt.Printf("probe=unexpected_control_result score=%d expected=100\n", result.Score)
		return 1
	default:
		fmt.Println("probe=ok operation=score expected=100")
		return 0
	}
}

func probeHealth() int {
	client := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	response, err := client.Get("http://127.0.0.1:8080/health")
	if err != nil {
		fmt.Println("probe=transport_failed")
		return 1
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		fmt.Printf("probe=http_failed status=%d\n", response.StatusCode)
		return 1
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	if err != nil || len(data) > 16384 {
		fmt.Println("probe=body_failed")
		return 1
	}

	fmt.Println("probe=ok operation=health")
	return 0
}
