package app

import (
	"context"
	"errors"
	"testing"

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
