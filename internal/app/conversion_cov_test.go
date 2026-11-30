package app

import (
	"context"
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
