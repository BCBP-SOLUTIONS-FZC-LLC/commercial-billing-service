package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
)

// TestJobsMap verifies the job map keys match the expected LLD job names.
func TestJobsMap(t *testing.T) {
	if _, ok := Jobs["saga-sweeper"]; !ok {
		t.Error("Jobs map missing saga-sweeper")
	}
	if _, ok := Jobs["seat-renewal"]; !ok {
		t.Error("Jobs map missing seat-renewal")
	}
	if _, ok := Jobs["trial-addon-report"]; !ok {
		t.Error("Jobs map missing trial-addon-report")
	}
}

// The CronJob list is LLD §13.2: eleven jobs, including pii-minimisation
// (BIL-OPS-9), renewal-repricing (BIL-SUB-8) and trial-addon-report
// (BL-OQ-32, rev 0.77).
func TestJobListMatchesLLD(t *testing.T) {
	want := map[string]string{
		"saga-sweeper":           "* * * * *",
		"seat-renewal":           "*/15 * * * *",
		"downgrade-apply":        "*/15 * * * *",
		"purchase-expiry":        "*/5 * * * *",
		"seat-projection-check":  "7,37 * * * *",
		"pii-minimisation":       "0 5 * * *",
		"outbox-prune":           "0 3 * * *",
		"processed-events-prune": "0 4 * * *",
		"renewal-repricing":      "20 * * * *",
		"idempotency-prune":      "30 4 * * *",
		"trial-addon-report":     "0 6 * * *",
	}
	if len(Jobs) != len(want) {
		t.Fatalf("got %d jobs, want %d", len(Jobs), len(want))
	}
	for name, sched := range want {
		if Jobs[name] != sched {
			t.Errorf("%s schedule = %q, want %q", name, Jobs[name], sched)
		}
		if runners[name] == nil {
			t.Errorf("%s has no runner", name)
		}
	}
	if len(runners) != len(want) {
		t.Errorf("got %d runners, want %d", len(runners), len(want))
	}
}

func TestUnknownJobIsUsageError(t *testing.T) {
	never := func(string) int { t.Fatal("exec called"); return 0 }
	if got := run([]string{"--job", "nope"}, never); got != exitUsage {
		t.Fatalf("want %d, got %d", exitUsage, got)
	}
	if got := run(nil, never); got != exitUsage {
		t.Fatalf("missing --job: want %d, got %d", exitUsage, got)
	}
}

func TestKnownJobIsExecuted(t *testing.T) {
	var ran string
	if got := run([]string{"--job", "saga-sweeper"}, func(n string) int { ran = n; return exitOK }); got != exitOK || ran != "saga-sweeper" {
		t.Fatalf("got %d, ran %q", got, ran)
	}
}

type nopLog struct{}

func (nopLog) Debug(string, map[string]any) {}
func (nopLog) Info(string, map[string]any)  {}
func (nopLog) Warn(string, map[string]any)  {}
func (nopLog) Error(string, map[string]any) {}

// A job error fails the run; failed items alone do not (retried next run).
func TestRunJobExitStatus(t *testing.T) {
	d := deps{pruneOutbox: func(context.Context, time.Duration) (int64, error) { return 3, nil },
		pruneProcessed: func(context.Context, time.Duration) (int64, error) { return 0, errors.New("db down") }}
	if got, outcome := runJob(context.Background(), "outbox-prune", d, nopLog{}); got != exitOK || outcome != "success" {
		t.Fatalf("outbox-prune: want %d, got %d", exitOK, got)
	}
	if got, outcome := runJob(context.Background(), "processed-events-prune", d, nopLog{}); got != exitFailed || outcome != "failure" {
		t.Fatalf("processed-events-prune: want %d, got %d", exitFailed, got)
	}
	_ = app.JobResult{}
}
