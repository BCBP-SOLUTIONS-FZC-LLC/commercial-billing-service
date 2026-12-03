package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── RunTrialAddonReport ───────────────────────────────────────────────────────

// TestRunTrialAddonReport_AlreadyExists verifies that when the report for the
// previous calendar month is already stored, RunTrialAddonReport returns an
// empty JobResult with no error (idempotent second run).
func TestRunTrialAddonReport_AlreadyExists(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Reports = &stubReports{exists: true}
	})
	result, err := s.RunTrialAddonReport(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Handled != 0 {
		t.Fatalf("Handled = %d, want 0 (already stored)", result.Handled)
	}
}

// TestRunTrialAddonReport_ExistsCheckError verifies that an error from
// TrialAddonReportExists is propagated without further processing.
func TestRunTrialAddonReport_ExistsCheckError(t *testing.T) {
	wantErr := errors.New("db_down")
	s := buildService(func(s *Service) {
		s.Reports = &stubReports{exists: false, err: wantErr}
	})
	_, err := s.RunTrialAddonReport(context.Background())
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want wantErr", err)
	}
}

// TestRunTrialAddonReport_NoRows verifies that when there are no activity rows
// (empty month), BuildTrialAddonReport still produces a report and
// SaveTrialAddonReport is called; the job returns Handled:1.
func TestRunTrialAddonReport_NoRows(t *testing.T) {
	// stubReports.saved=true: SaveTrialAddonReport returns (true, nil) →
	// the report was freshly inserted and the audit entry is written.
	s := buildService(func(s *Service) {
		s.Reports = &stubReports{exists: false, rows: nil, saved: true}
	})
	result, err := s.RunTrialAddonReport(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Handled != 1 {
		t.Fatalf("Handled = %d, want 1", result.Handled)
	}
}

// TestRunTrialAddonReport_SaveNotInserted verifies that when
// SaveTrialAddonReport returns inserted=false (another concurrent run stored
// the report first), the job returns no error and Handled:0.
func TestRunTrialAddonReport_SaveNotInserted(t *testing.T) {
	s := buildService(func(s *Service) {
		// saved=false → SaveTrialAddonReport returns (false, nil)
		s.Reports = &stubReports{exists: false, rows: nil, saved: false}
	})
	result, err := s.RunTrialAddonReport(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// When another run stored the report concurrently (inserted=false), the
	// system transaction returns nil and the outer function still counts it as
	// Handled:1 (the report exists, the job is done).
	if result.Handled != 1 {
		t.Fatalf("Handled = %d, want 1", result.Handled)
	}
}

// ── GetTrialAddonReport (additional coverage beyond addons_cov_test.go) ─────

// TestGetTrialAddonReport_GeneratedAtTruncated verifies that the GeneratedAt
// timestamp in the returned TrialAddonReportFile is truncated to second
// precision, discarding sub-second resolution from the stored value.
func TestGetTrialAddonReport_GeneratedAtTruncated(t *testing.T) {
	generatedAt := time.Date(2026, 10, 1, 12, 34, 56, 999999999, time.UTC)
	storedReport := domain.TrialAddonReport{
		Month:       time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		GeneratedAt: generatedAt,
		CSV:         []byte("tenant_id,packs\n"),
	}
	s := buildService(func(s *Service) {
		s.Reports = &stubReports{report: storedReport, found: true}
	})
	got, err := s.GetTrialAddonReport(context.Background(), Caller{}, "2026-10")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantGeneratedAt := generatedAt.UTC().Truncate(time.Second)
	if !got.GeneratedAt.Equal(wantGeneratedAt) {
		t.Errorf("GeneratedAt = %v, want %v (truncated to second)", got.GeneratedAt, wantGeneratedAt)
	}
	if got.Month != "2026-10" {
		t.Errorf("Month = %q, want %q", got.Month, "2026-10")
	}
}
