package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── ExpireStale ─────────────────────────────────────────────────────────────

// TestExpireStale_NoStaleWork verifies the no-op path: when the job repo
// returns an empty stale-work list the job returns (JobResult{}, nil).
func TestExpireStale_NoStaleWork(t *testing.T) {
	s := buildService() // stubJobs.stale is nil → StaleWork returns empty
	res, err := s.ExpireStale(context.Background())
	if err != nil {
		t.Fatalf("ExpireStale: unexpected error: %v", err)
	}
	if res.Handled != 0 || res.Failed != 0 {
		t.Fatalf("ExpireStale: got %+v, want JobResult{}", res)
	}
}

// TestExpireStale_RepoError verifies that an error from StaleWork propagates.
func TestExpireStale_RepoError(t *testing.T) {
	repoErr := errors.New("stale_work_error")
	s := buildService(func(s *Service) {
		s.Jobs = &stubJobs{err: repoErr}
	})
	_, err := s.ExpireStale(context.Background())
	if !errors.Is(err, repoErr) {
		t.Fatalf("ExpireStale: expected repo error, got %v", err)
	}
}

// ── SweepSagas ──────────────────────────────────────────────────────────────

// TestSweepSagas_NoneOverdue covers the quiet path: no overdue sagas, no due
// sagas.
func TestSweepSagas_NoneOverdue(t *testing.T) {
	s := buildService() // stubJobs.refs nil, overdue 0
	_, err := s.SweepSagas(context.Background())
	if err != nil {
		t.Fatalf("SweepSagas: unexpected error: %v", err)
	}
}

// TestSweepSagas_OverdueSagaAlerted exercises the branch where OverdueSagas
// returns one unalerted ref and MarkSagaAlerted returns true (already
// alerted → logs the SEV-2 message).
func TestSweepSagas_OverdueSagaAlerted(t *testing.T) {
	cl := &capturingLog{}
	s := buildService(func(s *Service) {
		s.Jobs = &stubJobs{
			refs:    []port.SagaRef{{SagaID: "s1", TenantID: tenantA}},
			overdue: 1,
			alerted: true,
		}
		s.Log = cl
	})
	_, err := s.SweepSagas(context.Background())
	if err != nil {
		t.Fatalf("SweepSagas: unexpected error: %v", err)
	}
	// At least one log message should have been emitted for the SEV-2 alert.
	if len(cl.msgs) == 0 {
		t.Fatal("SweepSagas: expected at least one log message for overdue saga, got none")
	}
}

// TestSweepSagas_RepoError exercises the error path when OverdueSagas fails.
func TestSweepSagas_RepoError(t *testing.T) {
	repoErr := errors.New("overdue_sagas_error")
	s := buildService(func(s *Service) {
		s.Jobs = &stubJobs{err: repoErr}
	})
	_, err := s.SweepSagas(context.Background())
	if !errors.Is(err, repoErr) {
		t.Fatalf("SweepSagas: expected repo error, got %v", err)
	}
}

// ── PruneIdempotency ────────────────────────────────────────────────────────

// TestPruneIdempotency_NoTenants verifies the no-op path: when there are no
// tenants with expired idempotency records the job returns (JobResult{}, nil).
func TestPruneIdempotency_NoTenants(t *testing.T) {
	s := buildService() // stubJobs.tenants nil → ExpiredIdempotencyTenants returns empty
	res, err := s.PruneIdempotency(context.Background())
	if err != nil {
		t.Fatalf("PruneIdempotency: unexpected error: %v", err)
	}
	if res.Handled != 0 || res.Failed != 0 {
		t.Fatalf("PruneIdempotency: got %+v, want JobResult{}", res)
	}
}

// TestPruneIdempotency_RepoError verifies that an error from
// ExpiredIdempotencyTenants propagates to the caller.
func TestPruneIdempotency_RepoError(t *testing.T) {
	repoErr := errors.New("idem_tenants_error")
	s := buildService(func(s *Service) {
		s.Jobs = &stubJobs{err: repoErr}
	})
	_, err := s.PruneIdempotency(context.Background())
	if !errors.Is(err, repoErr) {
		t.Fatalf("PruneIdempotency: expected repo error, got %v", err)
	}
}

// ── MinimisePII ─────────────────────────────────────────────────────────────

// TestMinimisePII_NoCandidates verifies the no-op path: when PIICandidates
// returns an empty list the job returns (JobResult{}, nil).
func TestMinimisePII_NoCandidates(t *testing.T) {
	s := buildService() // stubJobs.pii nil → PIICandidates returns empty
	res, err := s.MinimisePII(context.Background())
	if err != nil {
		t.Fatalf("MinimisePII: unexpected error: %v", err)
	}
	if res.Handled != 0 || res.Failed != 0 {
		t.Fatalf("MinimisePII: got %+v, want JobResult{}", res)
	}
}

// TestMinimisePII_RepoError verifies that an error from PIICandidates
// propagates to the caller.
func TestMinimisePII_RepoError(t *testing.T) {
	repoErr := errors.New("pii_candidates_error")
	s := buildService(func(s *Service) {
		s.Jobs = &stubJobs{err: repoErr}
	})
	_, err := s.MinimisePII(context.Background())
	if !errors.Is(err, repoErr) {
		t.Fatalf("MinimisePII: expected repo error, got %v", err)
	}
}

// ── RunLifecycleFollowUps (job entry-point from jobs.go perspective) ────────

// TestPriceAtRenewal_NilCurrentPeriodEnd covers line 221 of jobs.go: when the
// subscription has no CurrentPeriodEnd, priceAtRenewal returns the current
// price without looking up plan changes.
func TestPriceAtRenewal_NilCurrentPeriodEnd(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Prices = &stubPrices{
			price: domain.PlanPrice{PriceID: "p1", Plan: domain.PlanStarter, Currency: "USD", UnitAmountMinor: 1000},
			found: true,
		}
	})
	sub := domain.Subscription{Plan: domain.PlanStarter, TenantID: tenantA, CurrentPeriodEnd: nil}
	item := domain.SubscriptionItem{PriceID: "p1", Quantity: 5}
	price, err := s.priceAtRenewal(context.Background(), sub, item)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if price.PriceID != "p1" {
		t.Errorf("expected price p1, got %q", price.PriceID)
	}
}

// TestRunLifecycleFollowUps_NoFollowUps_Jobs is an additional smoke-test from
// the jobs angle: the follow-up loop returns immediately with 0 when the
// FollowUp repo is empty.
func TestRunLifecycleFollowUps_NoFollowUps_Jobs(t *testing.T) {
	s := buildService()
	n, err := s.RunLifecycleFollowUps(context.Background(), 100)
	if err != nil || n != 0 {
		t.Fatalf("RunLifecycleFollowUps: n=%d err=%v", n, err)
	}
}

// splitReportsActivity lets TrialAddonReportExists succeed (exists=false) while
// making TrialAddonActivity return an error — isolating line 27 in trial_report.go.
type splitReportsActivity struct {
	stubReports
	activityErr error
}

func (s *splitReportsActivity) TrialAddonReportExists(_ context.Context, _ time.Time) (bool, error) {
	return false, nil // report does not exist: proceed
}

func (s *splitReportsActivity) TrialAddonActivity(_ context.Context, _, _ time.Time) ([]domain.TrialAddonReportRow, error) {
	return nil, s.activityErr
}

// TestRunTrialAddonReport_ActivityError covers line 27 of trial_report.go:
// when Reports.TrialAddonActivity returns a repo error (after exists=false),
// RunTrialAddonReport propagates it.
func TestRunTrialAddonReport_ActivityError(t *testing.T) {
	actErr := errors.New("activity repo error")
	s := buildService(func(s *Service) {
		s.Reports = &splitReportsActivity{activityErr: actErr}
	})
	_, err := s.RunTrialAddonReport(context.Background())
	if !errors.Is(err, actErr) {
		t.Fatalf("expected activity error, got %v", err)
	}
}

// splitReportsSave lets TrialAddonReportExists and TrialAddonActivity succeed
// but makes SaveTrialAddonReport return an error — covering line 45.
type splitReportsSave struct {
	stubReports
	saveErr error
}

func (s *splitReportsSave) TrialAddonReportExists(_ context.Context, _ time.Time) (bool, error) {
	return false, nil
}

func (s *splitReportsSave) TrialAddonActivity(_ context.Context, _, _ time.Time) ([]domain.TrialAddonReportRow, error) {
	return nil, nil // empty rows, no error
}

func (s *splitReportsSave) SaveTrialAddonReport(_ context.Context, _ domain.TrialAddonReport) (bool, error) {
	return false, s.saveErr
}

// TestRunTrialAddonReport_SaveError covers line 45 of trial_report.go:
// when Reports.SaveTrialAddonReport returns an error inside the SysTx block,
// RunTrialAddonReport propagates it.
func TestRunTrialAddonReport_SaveError(t *testing.T) {
	saveErr := errors.New("save report error")
	s := buildService(func(s *Service) {
		s.Reports = &splitReportsSave{saveErr: saveErr}
	})
	_, err := s.RunTrialAddonReport(context.Background())
	if !errors.Is(err, saveErr) {
		t.Fatalf("expected save error, got %v", err)
	}
}
