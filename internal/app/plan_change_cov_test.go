package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// TestPreviewPlanChange_NoSubscription exercises the error path when the
// tenant has no paid subscription.
func TestPreviewPlanChange_NoSubscription(t *testing.T) {
	// stubSubs with sub == nil returns ErrSubscriptionRequired from Live.
	s := buildService()
	_, err := s.PreviewPlanChange(
		context.Background(),
		Caller{TenantID: tenantA, Roles: []string{"billing:manage"}},
		tenantA,
		PlanChangePreviewRequest{TargetPlan: "pro"},
	)
	if err == nil {
		t.Fatal("PreviewPlanChange: expected error when no subscription, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	// liveForChange returns ErrSubscriptionRequired when Live returns found=false.
	if de.Code != domain.ErrSubscriptionRequired {
		t.Fatalf("expected ErrSubscriptionRequired, got %v", de.Code)
	}
}

// TestPreviewPlanChange_SamePlan exercises the error path when the caller
// requests the same plan the subscription is already on.
func TestPreviewPlanChange_SamePlan(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-1",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
		Plan:                  domain.PlanCode("pro"),
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		// stubPrices with no price set — Get will return zero value
	})
	_, err := s.PreviewPlanChange(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		PlanChangePreviewRequest{TargetPlan: "pro"},
	)
	if err == nil {
		t.Fatal("PreviewPlanChange(same plan): expected error, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrSamePlan {
		t.Fatalf("expected ErrSamePlan, got %v", de.Code)
	}
}

// TestCancelPlanChange_NoPendingChange covers B-P5 when there is no open
// scheduled plan change — expected ErrPlanChangeNotFound.
func TestCancelPlanChange_NoPendingChange(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-1",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		// stubChanges with found=false (default zero value)
		s.Changes = &stubChanges{found: false}
	})
	err := s.CancelPlanChange(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
	)
	if err == nil {
		t.Fatal("CancelPlanChange: expected error when no scheduled change, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrPlanChangeNotFound {
		t.Fatalf("expected ErrPlanChangeNotFound, got %v", de.Code)
	}
}

// TestCancelPlanChange_RepoError covers B-P5 when the Changes repo returns
// an error on Open — the error propagates up.
func TestCancelPlanChange_RepoError(t *testing.T) {
	repoErr := errors.New("db_down")
	s := buildService(func(s *Service) {
		s.Changes = &stubChanges{err: repoErr}
	})
	err := s.CancelPlanChange(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
	)
	if !errors.Is(err, repoErr) {
		t.Fatalf("CancelPlanChange: expected repo error, got %v", err)
	}
}

// TestChangePlan_NoSubscription covers B-P4 when there is no live
// subscription — the service returns an error immediately.
func TestChangePlan_NoSubscription(t *testing.T) {
	// stubSubs with nil sub causes liveForChange to fail.
	s := buildService()
	_, err := s.ChangePlan(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		PlanChangeRequest{TargetPlan: "pro", RecordVersion: 1},
	)
	if err == nil {
		t.Fatal("ChangePlan: expected error when no subscription, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrSubscriptionRequired {
		t.Fatalf("expected ErrSubscriptionRequired, got %v", de.Code)
	}
}

// TestChangePlan_SamePlan covers B-P4 when the requested plan equals the
// current plan — ErrSamePlan.
func TestChangePlan_SamePlan(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-1",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
		Plan:                  domain.PlanCode("enterprise"),
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
	})
	_, err := s.ChangePlan(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		PlanChangeRequest{TargetPlan: "enterprise", RecordVersion: 0},
	)
	if err == nil {
		t.Fatal("ChangePlan(same plan): expected error, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrSamePlan {
		t.Fatalf("expected ErrSamePlan, got %v", de.Code)
	}
}

// ---------------------------------------------------------------------------
// New branch-coverage tests
// ---------------------------------------------------------------------------

// TestPreviewPlanChange_TargetPriceNotFound exercises the error path when
// the prices repo returns found=false for the requested target plan.
func TestPreviewPlanChange_TargetPriceNotFound(t *testing.T) {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	sub := &domain.Subscription{
		BillingSubscriptionID:  "sub-1",
		TenantID:               tenantA,
		Status:                 domain.StatusActive,
		Plan:                   domain.PlanCode("starter"),
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		RecordVersion:          5,
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		// PriceAt returns found=false → targetPrice returns ErrPriceNotAvailable.
		s.Prices = &stubPrices{found: false}
	})
	_, err := s.PreviewPlanChange(
		context.Background(),
		Caller{TenantID: tenantA, Roles: []string{"billing:manage"}},
		tenantA,
		PlanChangePreviewRequest{TargetPlan: "pro"},
	)
	if err == nil {
		t.Fatal("PreviewPlanChange: expected error when price not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrPriceNotAvailable {
		t.Fatalf("expected ErrPriceNotAvailable, got %v", de.Code)
	}
}

// TestPreviewPlanChange_ProviderNotFound exercises the error path when the
// subscription's provider name is not in the registry.
func TestPreviewPlanChange_ProviderNotFound(t *testing.T) {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	pricePID := "price_xxx"
	sub := &domain.Subscription{
		BillingSubscriptionID:  "sub-1",
		TenantID:               tenantA,
		Status:                 domain.StatusActive,
		Plan:                   domain.PlanCode("starter"),
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		RecordVersion:          5,
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		s.Prices = &stubPrices{found: true, price: domain.PlanPrice{ProviderPriceID: &pricePID}}
		// stubRegistry with prov==nil causes Loaded to return false.
		s.Providers = &stubRegistry{}
	})
	_, err := s.PreviewPlanChange(
		context.Background(),
		Caller{TenantID: tenantA, Roles: []string{"billing:manage"}},
		tenantA,
		PlanChangePreviewRequest{TargetPlan: "pro"},
	)
	if err == nil {
		t.Fatal("PreviewPlanChange: expected error when provider not loaded, got nil")
	}
}

// TestPreviewPlanChange_DowngradeIAMError exercises the downgrade path when
// the IAM PlanChangeCheck call returns an error.
func TestPreviewPlanChange_DowngradeIAMError(t *testing.T) {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	pricePID := "price_xxx"
	sub := &domain.Subscription{
		BillingSubscriptionID:  "sub-1",
		TenantID:               tenantA,
		Status:                 domain.StatusActive,
		Plan:                   domain.PlanCode("pro"),
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		RecordVersion:          5,
	}
	iamErr := errors.New("iam down")
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		s.Prices = &stubPrices{found: true, price: domain.PlanPrice{ProviderPriceID: &pricePID}}
		s.Providers = &stubRegistry{prov: &capableProvider{}}
		s.Core = &stubCore{err: iamErr}
	})
	_, err := s.PreviewPlanChange(
		context.Background(),
		Caller{TenantID: tenantA, Roles: []string{"billing:manage"}},
		tenantA,
		// "starter" is a downgrade from "pro"
		PlanChangePreviewRequest{TargetPlan: "starter"},
	)
	if !errors.Is(err, iamErr) {
		t.Fatalf("PreviewPlanChange: expected IAM error, got %v", err)
	}
}

// TestPreviewPlanChange_DowngradeBlocked exercises the downgrade path when
// IAM returns Allowed=false with a blocker — the preview carries the check.
func TestPreviewPlanChange_DowngradeBlocked(t *testing.T) {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	pricePID := "price_xxx"
	sub := &domain.Subscription{
		BillingSubscriptionID:  "sub-1",
		TenantID:               tenantA,
		Status:                 domain.StatusActive,
		Plan:                   domain.PlanCode("pro"),
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		RecordVersion:          5,
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		s.Prices = &stubPrices{found: true, price: domain.PlanPrice{ProviderPriceID: &pricePID}}
		s.Providers = &stubRegistry{prov: &capableProvider{}}
		s.Core = &stubCore{check: port.PlanChangeCheck{
			Allowed:  false,
			Blockers: []port.PlanChangeBlock{{Code: "seats_over_limit", Detail: "too many seats"}},
		}}
	})
	preview, err := s.PreviewPlanChange(
		context.Background(),
		Caller{TenantID: tenantA, Roles: []string{"billing:manage"}},
		tenantA,
		PlanChangePreviewRequest{TargetPlan: "starter"},
	)
	if err != nil {
		t.Fatalf("PreviewPlanChange: unexpected error: %v", err)
	}
	if preview.Check == nil {
		t.Fatal("PreviewPlanChange: expected Check to be set for downgrade, got nil")
	}
	if preview.Check.Allowed {
		t.Fatal("PreviewPlanChange: expected Check.Allowed=false, got true")
	}
	if len(preview.Check.Blockers) != 1 {
		t.Fatalf("PreviewPlanChange: expected 1 blocker, got %d", len(preview.Check.Blockers))
	}
	if preview.Check.Blockers[0].Code != "seats_over_limit" {
		t.Fatalf("PreviewPlanChange: unexpected blocker code: %v", preview.Check.Blockers[0].Code)
	}
}

// TestChangePlan_RecordVersionMismatch covers the optimistic-lock check in
// changePlan: when the caller's RecordVersion differs from the subscription's,
// ErrOptimisticLockConflict is returned.
func TestChangePlan_RecordVersionMismatch(t *testing.T) {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	sub := &domain.Subscription{
		BillingSubscriptionID:  "sub-1",
		TenantID:               tenantA,
		Status:                 domain.StatusActive,
		Plan:                   domain.PlanCode("pro"),
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		RecordVersion:          5,
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
	})
	_, err := s.ChangePlan(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		// RecordVersion=3 does not match sub.RecordVersion=5
		PlanChangeRequest{TargetPlan: "starter", RecordVersion: 3},
	)
	if err == nil {
		t.Fatal("ChangePlan: expected error on record version mismatch, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrOptimisticLockConflict {
		t.Fatalf("expected ErrOptimisticLockConflict, got %v", de.Code)
	}
}

// TestChangePlan_TargetPriceNotFound covers the error path in changePlan when
// the prices repo returns found=false for the target plan.
func TestChangePlan_TargetPriceNotFound(t *testing.T) {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	sub := &domain.Subscription{
		BillingSubscriptionID:  "sub-1",
		TenantID:               tenantA,
		Status:                 domain.StatusActive,
		Plan:                   domain.PlanCode("pro"),
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		RecordVersion:          5,
	}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		s.Prices = &stubPrices{found: false}
	})
	_, err := s.ChangePlan(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		PlanChangeRequest{TargetPlan: "starter", RecordVersion: 5},
	)
	if err == nil {
		t.Fatal("ChangePlan: expected error when price not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrPriceNotAvailable {
		t.Fatalf("expected ErrPriceNotAvailable, got %v", de.Code)
	}
}

// planProviderWithRelease is a minimal PaymentProvider that has
// Schedules=true (so the downgrade path is reached) and returns a
// configurable error from ReleaseSchedule.
type planProviderWithRelease struct {
	port.PaymentProvider
	releaseErr error
}

func (p *planProviderWithRelease) Name() string { return "stripe" }
func (p *planProviderWithRelease) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{RecurringSubscriptions: true, Schedules: true}
}
func (p *planProviderWithRelease) ReleaseSchedule(_ context.Context, _ port.ScheduleRef, _ string) error {
	return p.releaseErr
}

// TestCancelPlanChange_ProviderReleaseError covers the path in CancelPlanChange
// where an open scheduled change is found and the provider's ReleaseSchedule
// call returns an error.
func TestCancelPlanChange_ProviderReleaseError(t *testing.T) {
	schedID := "sched_abc"
	change := domain.PlanChangeRequest{
		ChangeID:           "chg-1",
		TenantID:           tenantA,
		Direction:          domain.DirectionDowngrade,
		Status:             domain.ChangeScheduled,
		ProviderScheduleID: &schedID,
	}
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-1",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
		Provider:              "stripe",
	}
	releaseErr := errors.New("provider schedule release failed")
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: sub}
		s.Changes = &stubChanges{change: change, found: true}
		s.Providers = &stubRegistry{prov: &planProviderWithRelease{releaseErr: releaseErr}}
	})
	err := s.CancelPlanChange(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
	)
	if err == nil {
		t.Fatal("CancelPlanChange: expected error when provider release fails, got nil")
	}
}

// TestCancelPlanChange_SubsGetError covers line 522: when Subs.Get fails after
// Changes.Open returns a scheduled plan change, the error is propagated.
func TestCancelPlanChange_SubsGetError(t *testing.T) {
	subsErr := errors.New("subs get error")
	s := buildService(func(s *Service) {
		s.Changes = &stubChanges{
			change: domain.PlanChangeRequest{
				ChangeID:              "chg_1",
				TenantID:              tenantA,
				BillingSubscriptionID: "sub_1",
				Status:                domain.ChangeScheduled,
			},
			found: true,
		}
		s.Subs = &stubSubs{sub: &domain.Subscription{BillingSubscriptionID: "sub_1"}, err: subsErr}
	})
	err := s.CancelPlanChange(context.Background(), Caller{TenantID: tenantA}, tenantA)
	if !errors.Is(err, subsErr) {
		t.Fatalf("expected subs error, got %v", err)
	}
}

// TestReloadUpgrade_NotFound covers the !found branch of reloadUpgrade: when
// the plan change request no longer exists, ErrInternal is returned.
func TestReloadUpgrade_NotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Changes = &stubChanges{found: false}
	})
	req := domain.PlanChangeRequest{TenantID: tenantA, ChangeID: "chg_1"}
	_, _, err := s.reloadUpgrade(context.Background(), req)
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrInternal {
		t.Fatalf("expected ErrInternal, got %v", err)
	}
}

// TestReloadUpgrade_RepoError covers the error propagation path.
func TestReloadUpgrade_RepoError(t *testing.T) {
	repoErr := errors.New("db error")
	s := buildService(func(s *Service) {
		s.Changes = &stubChanges{err: repoErr}
	})
	req := domain.PlanChangeRequest{TenantID: tenantA, ChangeID: "chg_1"}
	_, _, err := s.reloadUpgrade(context.Background(), req)
	if !errors.Is(err, repoErr) {
		t.Fatalf("expected repo error, got %v", err)
	}
}

// TestReloadUpgrade_PendingPayment verifies the isPendingPayment return value
// when the change is found with status pending_payment.
func TestReloadUpgrade_PendingPayment(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Changes = &stubChanges{
			change: domain.PlanChangeRequest{TenantID: tenantA, ChangeID: "chg_1", Status: domain.ChangePendingPayment},
			found:  true,
		}
	})
	req := domain.PlanChangeRequest{TenantID: tenantA, ChangeID: "chg_1"}
	_, isPending, err := s.reloadUpgrade(context.Background(), req)
	if err != nil || !isPending {
		t.Fatalf("expected isPending=true, err=nil; got isPending=%v err=%v", isPending, err)
	}
}
