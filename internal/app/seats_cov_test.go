package app

import (
	"context"
	"errors"
	"testing"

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
