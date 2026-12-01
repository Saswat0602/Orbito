package parity

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Case defines a single endpoint parity test case.
type Case struct {
	Name        string
	Module      string
	Method      string
	Path        string
	Headers     map[string]string
	Body        []byte
	RequireAuth bool
	Options     CompareOptions
}

// CaseResult holds the outcome of running a single Case against NestJS and Go.
type CaseResult struct {
	Case       Case       `json:"case"`
	Passed     bool       `json:"passed"`
	Mismatches []Mismatch `json:"mismatches,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// Report summarizes an entire parity test suite run.
type Report struct {
	Total    int          `json:"total"`
	Passed   int          `json:"passed"`
	Failed   int          `json:"failed"`
	PassRate float64      `json:"passRate"`
	Results  []CaseResult `json:"results"`
}

// Runner executes parity test cases concurrently or sequentially against two base URLs.
type Runner struct {
	nestURL string
	goURL   string
	client  *http.Client
	authTok string
}

// NewRunner creates a Runner targeting NestJS and Go HTTP base URLs.
func NewRunner(nestURL, goURL, authToken string) *Runner {
	return &Runner{
		nestURL: strings.TrimRight(nestURL, "/"),
		goURL:   strings.TrimRight(goURL, "/"),
		authTok: authToken,
		client:  &http.Client{Timeout: 15 * time.Second},
	}
}

// RunSuite executes every Case in order and builds a parity summary Report.
func (r *Runner) RunSuite(ctx context.Context, cases []Case) Report {
	rep := Report{
		Total:   len(cases),
		Results: make([]CaseResult, 0, len(cases)),
	}

	for _, tc := range cases {
		res := r.runSingle(ctx, tc)
		if res.Passed {
			rep.Passed++
		} else {
			rep.Failed++
		}
		rep.Results = append(rep.Results, res)
	}

	if rep.Total > 0 {
		rep.PassRate = float64(rep.Passed) / float64(rep.Total) * 100
	}
	return rep
}

func (r *Runner) runSingle(ctx context.Context, tc Case) CaseResult {
	corrID := fmt.Sprintf("parity-%d", time.Now().UnixNano())
	nestSnap, err := r.doRequest(ctx, r.nestURL+tc.Path, tc, corrID)
	if err != nil {
		return CaseResult{Case: tc, Passed: false, Error: "nestjs request failed: " + err.Error()}
	}
	goSnap, err := r.doRequest(ctx, r.goURL+tc.Path, tc, corrID)
	if err != nil {
		return CaseResult{Case: tc, Passed: false, Error: "go request failed: " + err.Error()}
	}

	diffs := CompareResponses(nestSnap, goSnap, tc.Options)
	return CaseResult{
		Case:       tc,
		Passed:     len(diffs) == 0,
		Mismatches: diffs,
	}
}

func (r *Runner) doRequest(ctx context.Context, targetURL string, tc Case, corrID string) (ResponseSnapshot, error) {
	var bodyReader io.Reader
	if len(tc.Body) > 0 {
		bodyReader = bytes.NewReader(tc.Body)
	}
	req, err := http.NewRequestWithContext(ctx, tc.Method, targetURL, bodyReader)
	if err != nil {
		return ResponseSnapshot{}, err
	}
	req.Header.Set("x-correlation-id", corrID)
	if len(tc.Body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if tc.RequireAuth && r.authTok != "" {
		req.Header.Set("Authorization", "Bearer "+r.authTok)
	}
	for k, v := range tc.Headers {
		req.Header.Set(k, v)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return ResponseSnapshot{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ResponseSnapshot{}, err
	}

	return ResponseSnapshot{
		StatusCode:    resp.StatusCode,
		ContentType:   resp.Header.Get("Content-Type"),
		CorrelationID: resp.Header.Get("x-correlation-id"),
		Body:          raw,
	}, nil
}
