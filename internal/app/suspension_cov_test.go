package app

import (
	"context"
	"errors"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// TestRunLifecycleFollowUps_NoFollowUps verifies the no-op path: when the
// FollowUp repo returns an empty list the job returns (0, nil) immediately.
func TestRunLifecycleFollowUps_NoFollowUps(t *testing.T) {
	// stubFollowUps with empty followUps slice (default zero value)
	s := buildService()
	n, err := s.RunLifecycleFollowUps(context.Background(), 100)
	if err != nil {
		t.Fatalf("RunLifecycleFollowUps: unexpected error: %v", err)
	}
	if n != 0 {
		t.Fatalf("RunLifecycleFollowUps: got n=%d, want 0", n)
	}
}

// TestRunLifecycleFollowUps_RepoError verifies that an error from the
// FollowUp repo is propagated to the caller.
func TestRunLifecycleFollowUps_RepoError(t *testing.T) {
	repoErr := errors.New("followup_db_error")
	s := buildService(func(s *Service) {
		s.FollowUps = &stubFollowUps{err: repoErr}
	})
	_, err := s.RunLifecycleFollowUps(context.Background(), 100)
	if !errors.Is(err, repoErr) {
		t.Fatalf("RunLifecycleFollowUps: expected repo error, got %v", err)
	}
}

// TestSetCollectionPause_NoLiveSubscription covers B-O10 when the tenant has
// no live subscription — expects ErrSubscriptionNotFound.
func TestSetCollectionPause_NoLiveSubscription(t *testing.T) {
	paused := true
	// stubSubs with sub == nil returns found=false from Live.
	s := buildService()
	_, err := s.SetCollectionPause(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		CollectionPauseRequest{Paused: &paused, Reason: "testing no subscription"},
	)
	if err == nil {
		t.Fatal("SetCollectionPause: expected error when no live subscription, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrSubscriptionNotFound {
		t.Fatalf("expected ErrSubscriptionNotFound, got %v", de.Code)
	}
}

// TestDisposeHeldInvoice_InvoiceNotFound covers the "invoice not found" early
// exit inside the tx (stubInvoices found=false).
func TestDisposeHeldInvoice_InvoiceNotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{found: false}
	})
	_, err := s.DisposeHeldInvoice(context.Background(), Caller{TenantID: tenantA}, tenantA, "inv_1",
		DispositionRequest{Action: "void", Reason: "test"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrInvoiceNotFound {
		t.Fatalf("expected ErrInvoiceNotFound, got %v", err)
	}
}

// TestDisposeHeldInvoice_NotHeld covers the "invoice not in held state" exit
// (HeldForReview=false → ErrInvoiceNotHeld).
func TestDisposeHeldInvoice_NotHeld(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{
			invoice: domain.Invoice{InvoiceID: "inv_1", TenantID: tenantA, Status: "open", HeldForReview: false},
			found:   true,
		}
	})
	_, err := s.DisposeHeldInvoice(context.Background(), Caller{TenantID: tenantA}, tenantA, "inv_1",
		DispositionRequest{Action: "void", Reason: "test"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrInvoiceNotHeld {
		t.Fatalf("expected ErrInvoiceNotHeld, got %v", err)
	}
}

// TestCloseOffboarded_CloseOpenAddonsError covers line 153: when closeOpenAddons
// fails, closeOffboarded propagates the error.
// closeOffboarded calls Subs.Get first (line 141) which must succeed; then
// closeOpenAddons calls Accounts.Get which fails here.
func TestCloseOffboarded_CloseOpenAddonsError(t *testing.T) {
	acctErr := errors.New("accounts get error in closeOpenAddons")
	endedSub := &domain.Subscription{BillingSubscriptionID: "sub_1", Status: domain.StatusEnded}
	s := buildService(func(s *Service) {
		// Step 1 (line 141): Subs.Get must succeed; use StatusEnded to skip closeSeatPurchaseInvoice
		s.Subs = &stubSubs{sub: endedSub}
		// closeOpenAddons → Accounts.Get returns error
		s.Accounts = &stubAccounts{acct: &domain.BillingAccount{}, err: acctErr}
	})
	err := s.closeOffboarded(context.Background(), tenantA, "sub_1")
	if !errors.Is(err, acctErr) {
		t.Fatalf("expected account error, got %v", err)
	}
}

// countingSubsGet fails Subs.Get after the Nth call, allowing step 1 (line 141)
// to succeed while making the locked block's Subs.Get (line 157) fail.
type countingSubsGet struct {
	stubSubs
	getCount  int
	failAfter int
	getErr    error
}

func (c *countingSubsGet) Get(ctx context.Context, id string) (domain.Subscription, error) {
	c.getCount++
	if c.getCount > c.failAfter {
		return domain.Subscription{}, c.getErr
	}
	return c.stubSubs.Get(ctx, id)
}

// TestCloseOffboarded_SubsGetError covers line 158: when the second Subs.Get
// (inside the locked block at line 157) fails, closeOffboarded propagates it.
func TestCloseOffboarded_SubsGetError(t *testing.T) {
	subsErr := errors.New("subs get error in locked block")
	endedSub := &domain.Subscription{BillingSubscriptionID: "sub_1", Status: domain.StatusEnded}
	s := buildService(func(s *Service) {
		// failAfter=1: first Subs.Get (line 141) succeeds, second (line 157) fails
		s.Subs = &countingSubsGet{
			stubSubs:  stubSubs{sub: endedSub},
			failAfter: 1,
			getErr:    subsErr,
		}
		// Accounts.Get must succeed for closeOpenAddons
		s.Accounts = &stubAccounts{acct: &domain.BillingAccount{}}
	})
	err := s.closeOffboarded(context.Background(), tenantA, "sub_1")
	if !errors.Is(err, subsErr) {
		t.Fatalf("expected subs error, got %v", err)
	}
}

// TestRunLifecycleFollowUps_PauseAction verifies that a "pause" follow-up is
// processed: setPause is called (which may fail), but the error is logged and
// the loop continues — RunLifecycleFollowUps still returns (1, nil).
func TestRunLifecycleFollowUps_PauseAction(t *testing.T) {
	s := buildService(func(s *Service) {
		s.FollowUps = &stubFollowUps{followUps: []port.FollowUp{
			{TenantID: tenantA, BillingSubscriptionID: "sub_1", Action: "pause"},
		}}
		// stubSubs with nil sub: Subs.Get returns ErrSubscriptionNotFound inside setPause.
		// The error is logged but not propagated.
	})
	n, err := s.RunLifecycleFollowUps(context.Background(), 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 follow-up processed, got %d", n)
	}
}

// TestRunLifecycleFollowUps_ResumeAction covers the "resume" case in the loop.
func TestRunLifecycleFollowUps_ResumeAction(t *testing.T) {
	s := buildService(func(s *Service) {
		s.FollowUps = &stubFollowUps{followUps: []port.FollowUp{
			{TenantID: tenantA, BillingSubscriptionID: "sub_1", Action: "resume"},
		}}
	})
	n, err := s.RunLifecycleFollowUps(context.Background(), 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1, got %d", n)
	}
}

// TestSetCollectionPause_LiveRepoError verifies that an error from the
// Subs.Live call propagates to the caller.
func TestSetCollectionPause_LiveRepoError(t *testing.T) {
	paused := false
	repoErr := errors.New("subs_live_error")
	s := buildService(func(s *Service) {
		s.Subs = &stubSubs{err: repoErr}
	})
	_, err := s.SetCollectionPause(
		context.Background(),
		Caller{TenantID: tenantA},
		tenantA,
		CollectionPauseRequest{Paused: &paused, Reason: "testing error propagation"},
	)
	if !errors.Is(err, repoErr) {
		t.Fatalf("SetCollectionPause: expected subs error, got %v", err)
	}
}
