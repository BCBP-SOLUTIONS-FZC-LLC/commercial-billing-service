package app

import (
	"context"
	"errors"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// subsWithLatest wraps stubSubs and adds a Latest implementation so that
// tests for SubscriptionHistory can use it without panicking on the
// embedded port.SubscriptionRepo interface method.
type subsWithLatest struct {
	*stubSubs
	sub   *domain.Subscription
	found bool
	err   error
}

func (s *subsWithLatest) Latest(_ context.Context, _ string) (domain.Subscription, bool, error) {
	if s.sub == nil {
		return domain.Subscription{}, s.found, s.err
	}
	return *s.sub, true, s.err
}

// Ensure subsWithLatest satisfies port.SubscriptionRepo.
var _ port.SubscriptionRepo = (*subsWithLatest)(nil)

// TestSubscriptionHistory_NoSubscription verifies that SubscriptionHistory
// returns an empty list (not an error) when there is no subscription for the
// tenant (Latest returns found=false).
func TestSubscriptionHistory_NoSubscription(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Subs = &subsWithLatest{
			stubSubs: &stubSubs{},
			found:    false,
		}
	})
	list, err := s.SubscriptionHistory(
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

// TestRunSagas_NoDueSagas verifies that RunSagas returns (0, nil) when the
// saga repo reports no due sagas.
func TestRunSagas_NoDueSagas(t *testing.T) {
	s := buildService(func(s *Service) {
		// stubSagas default: refs is nil → Due returns (nil, nil).
		s.Sagas = &stubSagas{refs: nil}
	})
	n, err := s.RunSagas(context.Background(), 50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 sagas handled, got %d", n)
	}
}

// TestGetSubscription_NoAccount verifies that GetSubscription returns a
// SubscriptionView with Status="none" when neither an account nor a
// subscription exists for the tenant.
func TestGetSubscription_NoAccount(t *testing.T) {
	s := buildService(func(s *Service) {
		// stubAccounts returns ErrSubscriptionNotFound when acct is nil;
		// stubSubs returns found=false when sub is nil.
		s.Accounts = &stubAccounts{acct: nil}
		s.Subs = &subsWithLatest{stubSubs: &stubSubs{sub: nil}}
	})
	view, err := s.GetSubscription(context.Background(), Caller{TenantID: tenantA}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Status != "none" {
		t.Errorf("expected status \"none\", got %q", view.Status)
	}
}

// newSubViewService creates a Service pre-wired to reach inFlight:
// Subs.Item and Prices.Get succeed; additional opts are applied after.
func newSubViewService(opts ...func(*Service)) *Service {
	return buildService(append([]func(*Service){
		func(s *Service) {
			s.Subs = &stubSubs{item: domain.SubscriptionItem{PriceID: "p1", Quantity: 5}}
			s.Prices = &stubPrices{price: domain.PlanPrice{UnitAmountMinor: 100, Currency: "USD"}}
		},
	}, opts...)...)
}

func subViewSub() domain.Subscription {
	return domain.Subscription{TenantID: tenantA, Status: domain.StatusActive, BillingSubscriptionID: "sub_1"}
}

// TestInFlight_ChangesOpenError covers line 95: when Changes.Open fails inside
// inFlight, the error propagates through subscriptionView.
func TestInFlight_ChangesOpenError(t *testing.T) {
	changesErr := errors.New("changes open error")
	s := newSubViewService(func(s *Service) {
		s.Changes = &stubChanges{err: changesErr}
	})
	_, err := s.subscriptionView(context.Background(), Caller{}, subViewSub(), nil)
	if !errors.Is(err, changesErr) {
		t.Fatalf("expected changes error, got %v", err)
	}
}

// TestInFlight_SchedulesOpenError covers line 105: when Schedules.Open fails
// inside inFlight (after Changes.Open succeeds), the error propagates.
func TestInFlight_SchedulesOpenError(t *testing.T) {
	schedsErr := errors.New("schedules open error")
	s := newSubViewService(func(s *Service) {
		s.Changes = &stubChanges{found: false}
		s.Schedules = &stubSchedules{err: schedsErr}
	})
	_, err := s.subscriptionView(context.Background(), Caller{}, subViewSub(), nil)
	if !errors.Is(err, schedsErr) {
		t.Fatalf("expected schedules error, got %v", err)
	}
}

// TestInFlight_SeatPurchasesOpenError covers line 111: when SeatPurchases.Open
// fails inside inFlight (after Changes and Schedules succeed), the error propagates.
func TestInFlight_SeatPurchasesOpenError(t *testing.T) {
	seatsErr := errors.New("seat purchases open error")
	s := newSubViewService(func(s *Service) {
		s.Changes = &stubChanges{found: false}
		s.Schedules = &stubSchedules{found: false}
		s.SeatPurchases = &stubSeatPurchases{err: seatsErr}
	})
	_, err := s.subscriptionView(context.Background(), Caller{}, subViewSub(), nil)
	if !errors.Is(err, seatsErr) {
		t.Fatalf("expected seat error, got %v", err)
	}
}

// TestInFlight_AddonsListError covers line 118: when Addons.List fails inside
// inFlight (after all earlier steps succeed), the error propagates.
func TestInFlight_AddonsListError(t *testing.T) {
	addonsErr := errors.New("addons list error")
	s := newSubViewService(func(s *Service) {
		s.Changes = &stubChanges{found: false}
		s.Schedules = &stubSchedules{found: false}
		s.SeatPurchases = &stubSeatPurchases{}
		s.Addons = &stubAddons{err: addonsErr}
	})
	_, err := s.subscriptionView(context.Background(), Caller{}, subViewSub(), nil)
	if !errors.Is(err, addonsErr) {
		t.Fatalf("expected addons error, got %v", err)
	}
}

// TestInFlight_SeatPurchaseFoundThenAddonsError covers lines 113-116 (3 stmts):
// when SeatPurchases.Open returns found=true, the else-if body builds the
// PurchaseView; then Addons.List fails propagating the error.
func TestInFlight_SeatPurchaseFoundThenAddonsError(t *testing.T) {
	addonsErr := errors.New("addons after seat found")
	s := newSubViewService(func(s *Service) {
		s.Changes = &stubChanges{found: false}
		s.Schedules = &stubSchedules{found: false}
		s.SeatPurchases = &stubSeatPurchases{
			purchase: domain.SeatPurchase{PurchaseID: "sp_1", BillingSubscriptionID: "sub_1", Status: domain.PurchasePendingPayment},
			found:    true,
		}
		s.Addons = &stubAddons{err: addonsErr}
	})
	_, err := s.subscriptionView(context.Background(), Caller{}, subViewSub(), nil)
	if !errors.Is(err, addonsErr) {
		t.Fatalf("expected addons error after seat found, got %v", err)
	}
}

// TestSubscriptionView_LockError covers the inFlight lock-error path: when
// Lock.LockTenant fails inside inFlight (called from subscriptionView), the
// error is propagated. Must get past Subs.Item and Prices.Get first.
func TestSubscriptionView_LockError(t *testing.T) {
	lockErr := errors.New("lock error in inFlight")
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{item: domain.SubscriptionItem{PriceID: "p1", Quantity: 5}}
		s.Prices = &stubPrices{price: domain.PlanPrice{UnitAmountMinor: 100, Currency: "USD"}}
		s.Lock = &fakeLockErr{err: lockErr}
	})
	sub := domain.Subscription{TenantID: tenantA, Status: domain.StatusActive, BillingSubscriptionID: "sub_1"}
	_, err := s.subscriptionView(context.Background(), Caller{}, sub, nil)
	if !errors.Is(err, lockErr) {
		t.Fatalf("expected lock error from inFlight, got %v", err)
	}
}

// fakeLockErr always fails LockTenant.
type fakeLockErr struct{ err error }

func (f *fakeLockErr) LockTenant(_ context.Context, _ string) error { return f.err }
