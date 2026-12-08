package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// TestGetSeatPurchase_NotFound verifies that GetSeatPurchase returns a
// non-nil error when the purchase repo reports found=false.
func TestGetSeatPurchase_NotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.SeatPurchases = &stubSeatPurchases{found: false}
	})
	_, err := s.GetSeatPurchase(context.Background(), Caller{TenantID: tenantA}, tenantA, "p1")
	if err == nil {
		t.Fatal("expected error for missing seat purchase, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrPurchaseNotFound {
		t.Fatalf("expected ErrPurchaseNotFound, got %v", err)
	}
}

// TestListSeatPurchases_Empty verifies that ListSeatPurchases returns an
// empty (non-nil) Items slice when the repo returns no rows.
func TestListSeatPurchases_Empty(t *testing.T) {
	s := buildService()
	list, err := s.ListSeatPurchases(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		Page{Limit: 20},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if list.Items == nil {
		t.Error("Items must be non-nil (empty slice, not nil)")
	}
	if len(list.Items) != 0 {
		t.Errorf("expected 0 items, got %d", len(list.Items))
	}
}

// TestCheckSeatProjection_NoSubscriptions verifies that CheckSeatProjection
// returns nil when LiveSubscriptions returns an empty page (no work to do).
func TestCheckSeatProjection_NoSubscriptions(t *testing.T) {
	// stubJobs default: liveSubs is nil → LiveSubscriptions returns (nil, nil).
	// An empty first page causes the paging loop to terminate immediately.
	s := buildService()
	_, err := s.CheckSeatProjection(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestPreviewSeats_NoSubscription verifies that PreviewSeats returns a
// non-nil error when no live subscription exists for the tenant.
func TestPreviewSeats_NoSubscription(t *testing.T) {
	s := buildService(func(s *Service) {
		// stubSubs with sub=nil causes Live → (_, false, nil) which makes
		// liveForChange return ErrSubscriptionRequired (or similar).
		s.Subs = &stubSubs{sub: nil}
	})
	_, err := s.PreviewSeats(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		SeatPreviewRequest{AddSeats: 5},
	)
	if err == nil {
		t.Fatal("expected error when no active subscription, got nil")
	}
}

// activeSubWithPeriod returns a minimal active subscription with a current
// period for use in PreviewSeats and reduction branch tests.
func activeSubWithPeriod() *domain.Subscription {
	t0 := now
	t1 := now.Add(30 * 24 * time.Hour)
	pID := "sub_xxx"
	return &domain.Subscription{
		Plan:                   "pro",
		Provider:               "stripe",
		ProviderSubscriptionID: &pID,
		CurrentPeriodStart:     &t0,
		CurrentPeriodEnd:       &t1,
		Status:                 domain.StatusActive,
	}
}

// TestPreviewSeats_MaxSeatsExceeded verifies that PreviewSeats returns
// ErrValidation when the resulting seat count would exceed MaxLicensedSeats.
func TestPreviewSeats_MaxSeatsExceeded(t *testing.T) {
	prov := &capableProvider{}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{
			sub:  activeSubWithPeriod(),
			item: domain.SubscriptionItem{Quantity: domain.MaxLicensedSeats, Kind: "seats"},
		}
		s.Prices = &stubPrices{price: domain.PlanPrice{UnitAmountMinor: 1000, Currency: "USD"}, found: true}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.PreviewSeats(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		SeatPreviewRequest{AddSeats: 1},
	)
	if err == nil {
		t.Fatal("expected error when seats would exceed max, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
}

// TestPreviewSeats_ProviderNotFound verifies that PreviewSeats returns an
// error (domain.ErrProviderNotEnabled) when the registry does not have the
// subscription's provider loaded.
func TestPreviewSeats_ProviderNotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{
			sub:  activeSubWithPeriod(),
			item: domain.SubscriptionItem{Quantity: 10, Kind: "seats"},
		}
		s.Prices = &stubPrices{price: domain.PlanPrice{UnitAmountMinor: 1000, Currency: "USD"}, found: true}
		// stubRegistry with prov=nil causes Loaded to return false.
		s.Providers = &stubRegistry{prov: nil}
	})
	_, err := s.PreviewSeats(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		SeatPreviewRequest{AddSeats: 1},
	)
	if err == nil {
		t.Fatal("expected error when provider not loaded, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrProviderNotEnabled {
		t.Fatalf("expected ErrProviderNotEnabled, got %v", err)
	}
}

// TestPreviewSeats_NoCurrentPeriod verifies that PreviewSeats returns
// ErrSubscriptionNotActive when the live subscription has no current period.
func TestPreviewSeats_NoCurrentPeriod(t *testing.T) {
	noPeriodSub := activeSubWithPeriod()
	noPeriodSub.CurrentPeriodStart = nil
	noPeriodSub.CurrentPeriodEnd = nil

	prov := &capableProvider{}
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{
			sub:  noPeriodSub,
			item: domain.SubscriptionItem{Quantity: 10, Kind: "seats"},
		}
		s.Prices = &stubPrices{price: domain.PlanPrice{UnitAmountMinor: 1000, Currency: "USD"}, found: true}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.PreviewSeats(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		SeatPreviewRequest{AddSeats: 1},
	)
	if err == nil {
		t.Fatal("expected error when subscription has no current period, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrSubscriptionNotActive {
		t.Fatalf("expected ErrSubscriptionNotActive, got %v", err)
	}
}

// fakeTxErr is a port.TxRunner / port.SystemTxRunner whose RunInTenantTx
// always returns an error, used to simulate a DB failure during PreviewSeats.
// (fakeSysTx is already used for the happy path; this one fails on tenant tx.)
type fakeTxErr struct{}

func (f *fakeTxErr) RunInTenantTx(_ context.Context, _ string, _ func(context.Context) error) error {
	return errors.New("db down")
}

func (f *fakeTxErr) RunInSystemTx(_ context.Context, fn func(context.Context) error) error {
	return fn(context.Background())
}

// fallbackProvider is a provider whose Proration capability is ProrationFallback
// so that PreviewSeats uses domain.Prorate (§8.5.3) instead of a provider call.
type fallbackProvider struct {
	port.PaymentProvider
}

func (f *fallbackProvider) Name() string { return "stripe" }
func (f *fallbackProvider) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{Proration: port.ProrationFallback}
}

// TestPreviewSeats_SaveError verifies that PreviewSeats propagates the error
// returned when Tx.RunInTenantTx fails (simulating a DB outage during the
// Previews.Save step).  Because s.Tx is shared for liveForChange and the Save
// call, the first RunInTenantTx failure is returned immediately.
func TestPreviewSeats_SaveError(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{
			sub:  activeSubWithPeriod(),
			item: domain.SubscriptionItem{Quantity: 10, Kind: "seats"},
		}
		s.Prices = &stubPrices{price: domain.PlanPrice{UnitAmountMinor: 1000, Currency: "USD"}, found: true}
		s.Providers = &stubRegistry{prov: &fallbackProvider{}}
		s.Tx = &fakeTxErr{}
	})
	_, err := s.PreviewSeats(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		SeatPreviewRequest{AddSeats: 1},
	)
	if err == nil {
		t.Fatal("expected error from Tx failure, got nil")
	}
}

// TestScheduleReduction_NoSubscription verifies that ScheduleReduction returns
// ErrSubscriptionNotActive when no live subscription exists for the tenant.
func TestScheduleReduction_NoSubscription(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: nil}
	})
	_, err := s.ScheduleReduction(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		ReductionRequest{TargetSeats: 5},
	)
	if err == nil {
		t.Fatal("expected error when no subscription, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrSubscriptionNotActive {
		t.Fatalf("expected ErrSubscriptionNotActive, got %v", err)
	}
}

// TestCancelReduction_ScheduleNotFound verifies that CancelReduction returns
// ErrScheduleNotFound when Schedules.Latest reports no open schedule.
func TestCancelReduction_ScheduleNotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{sub: activeSubWithPeriod()}
		// stubSchedules default: found=false → Latest returns (_, false, nil)
		s.Schedules = &stubSchedules{found: false}
	})
	err := s.CancelReduction(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
	)
	if err == nil {
		t.Fatal("expected error when no schedule found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrScheduleNotFound {
		t.Fatalf("expected ErrScheduleNotFound, got %v", err)
	}
}
