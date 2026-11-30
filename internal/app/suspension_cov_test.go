package app

import (
	"context"
	"errors"
	"testing"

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
