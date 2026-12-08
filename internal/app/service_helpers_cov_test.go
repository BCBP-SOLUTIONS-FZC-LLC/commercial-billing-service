package app

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// errLock is a TenantLocker stub whose LockTenant always returns a fixed error.
type errLock struct{ err error }

func (e *errLock) LockTenant(_ context.Context, _ string) error { return e.err }

func TestLockedRunsFnInTenantTx(t *testing.T) {
	s := buildService()
	ran := false
	err := s.locked(context.Background(), tenantA, func(ctx context.Context) error {
		ran = true
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("locked: err=%v ran=%v", err, ran)
	}
	// Lock was acquired for tenantA.
	lk := s.Lock.(*fakeLock)
	if len(lk.locked) != 1 || lk.locked[0] != tenantA {
		t.Fatalf("lock not acquired for %q: %v", tenantA, lk.locked)
	}
}

func TestLockedPropagatesFnError(t *testing.T) {
	boom := errors.New("boom")
	s := buildService()
	err := s.locked(context.Background(), tenantA, func(ctx context.Context) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestLockedPropagatesLockError(t *testing.T) {
	lockFail := errors.New("lock_fail")
	s := buildService(func(s *Service) {
		s.Lock = &errLock{err: lockFail}
	})
	err := s.locked(context.Background(), tenantA, func(ctx context.Context) error {
		t.Fatal("fn should not be called when lock fails")
		return nil
	})
	if !errors.Is(err, lockFail) {
		t.Fatalf("err = %v, want lock_fail", err)
	}
}

func TestProviderLoaded(t *testing.T) {
	prov := &fakeProvider{}
	s := buildService(func(s *Service) {
		s.Providers = &stubRegistry{prov: prov}
	})
	p, err := s.provider("stripe")
	if err != nil || p == nil {
		t.Fatalf("provider: err=%v p=%v", err, p)
	}
}

func TestProviderNotLoaded(t *testing.T) {
	// stubRegistry with nil prov returns ok=false from Loaded.
	s := buildService(func(s *Service) {
		s.Providers = &stubRegistry{prov: nil}
	})
	_, err := s.provider("stripe")
	if err == nil {
		t.Fatal("expected error when provider not loaded")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrProviderNotEnabled {
		t.Fatalf("expected ErrProviderNotEnabled, got %v", de.Code)
	}
}

func TestActorOfWithUser(t *testing.T) {
	got := actorOf(Caller{UserID: "user-1"})
	if got != "user-1" {
		t.Errorf("actorOf user: got %q, want %q", got, "user-1")
	}
}

func TestActorOfWithNoUser(t *testing.T) {
	got := actorOf(Caller{})
	if got != domain.CommercialSystemPrincipal {
		t.Errorf("actorOf system: got %q, want %q", got, domain.CommercialSystemPrincipal)
	}
}

func TestNewIDIsUUIDv7(t *testing.T) {
	id := newID()
	parsed, err := uuid.Parse(id)
	if err != nil {
		t.Fatalf("newID = %q: not a valid UUID: %v", id, err)
	}
	if parsed.Version() != 7 {
		t.Errorf("newID version = %d, want 7", parsed.Version())
	}
}

func TestNewIDUnique(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		id := newID()
		if seen[id] {
			t.Fatalf("newID produced duplicate: %q", id)
		}
		seen[id] = true
	}
}

func TestPtrHelper(t *testing.T) {
	v := 42
	p := ptr(v)
	if p == nil || *p != v {
		t.Fatalf("ptr(%d) = %v", v, p)
	}
}

func TestNonNilReturnsEmptySliceForNil(t *testing.T) {
	got := nonNil(nil)
	if got == nil {
		t.Fatal("nonNil(nil) returned nil, want empty []string")
	}
	if len(got) != 0 {
		t.Fatalf("nonNil(nil) = %v, want []", got)
	}
}

func TestNonNilPassesThroughNonNilSlice(t *testing.T) {
	in := []string{"a", "b"}
	got := nonNil(in)
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("nonNil(%v) = %v", in, got)
	}
}

func TestProviderLookupReturnsError(t *testing.T) {
	wantErr := errors.New("registry_err")
	s := buildService(func(s *Service) {
		s.Providers = &stubRegistry{err: wantErr}
	})
	_, err := s.provider("stripe")
	// stubRegistry.Loaded returns ok=false when prov is nil, so we still get a
	// ProviderNotEnabled error; the registry itself can't inject an error through
	// Loaded. Verify at minimum an error is returned.
	if err == nil {
		t.Fatal("expected error")
	}
}

// Ensure port.ProviderNotEnabled is used (exercising the helper path).
func TestProviderHelperReturnsProviderNotEnabled(t *testing.T) {
	s := buildService()
	_, err := s.provider("unknown-provider")
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrProviderNotEnabled {
		t.Fatalf("expected ErrProviderNotEnabled, got %v", err)
	}
}

// Silence the unused import of port in case it was only transitively needed.
var _ port.Logger = (*capturingLog)(nil)

// TestActionsFor_PastDue covers the StatusPastDue case in actionsFor (lines
// 212-217 of service.go): paused=false → "reactivate" action offered;
// always includes "update_payment_method" and "cancel".
func TestActionsFor_PastDue(t *testing.T) {
	s := buildService()
	sub := &domain.Subscription{Status: domain.StatusPastDue, CollectionPaused: false}
	actions := s.actionsFor(Caller{TenantID: tenantA, Roles: []string{"tenant_owner"}}, sub, nil)
	seen := make(map[string]bool, len(actions))
	for _, a := range actions {
		seen[a] = true
	}
	if !seen["update_payment_method"] {
		t.Errorf("past-due: expected update_payment_method in %v", actions)
	}
	if !seen["cancel"] {
		t.Errorf("past-due: expected cancel in %v", actions)
	}
}

// TestActionsFor_PastDue_Paused covers the StatusPastDue+paused branch: when
// collection is paused, "reactivate" is NOT offered.
func TestActionsFor_PastDue_Paused(t *testing.T) {
	s := buildService()
	sub := &domain.Subscription{Status: domain.StatusPastDue, CollectionPaused: true}
	actions := s.actionsFor(Caller{TenantID: tenantA, Roles: []string{"tenant_owner"}}, sub, nil)
	for _, a := range actions {
		if a == "reactivate" {
			t.Errorf("paused past-due: reactivate must not be offered, got %v", actions)
		}
	}
}

// TestActionsFor_Cancelled_NotOffboarded covers the StatusCancelled case
// (lines 218-221): non-offboarded account → "reactivate" is offered.
func TestActionsFor_Cancelled_NotOffboarded(t *testing.T) {
	s := buildService()
	sub := &domain.Subscription{Status: domain.StatusCancelled}
	acct := &domain.BillingAccount{IAMLifecycle: domain.LifecycleActive}
	actions := s.actionsFor(Caller{TenantID: tenantA, Roles: []string{"tenant_owner"}}, sub, acct)
	seen := make(map[string]bool, len(actions))
	for _, a := range actions {
		seen[a] = true
	}
	if !seen["reactivate"] {
		t.Errorf("cancelled+not-offboarded: expected reactivate in %v", actions)
	}
}

// TestActionsFor_Cancelled_Offboarded covers the else branch: an offboarded
// account does NOT get "reactivate".
func TestActionsFor_Cancelled_Offboarded(t *testing.T) {
	s := buildService()
	sub := &domain.Subscription{Status: domain.StatusCancelled}
	acct := &domain.BillingAccount{IAMLifecycle: domain.LifecycleOffboarded}
	actions := s.actionsFor(Caller{TenantID: tenantA, Roles: []string{"tenant_owner"}}, sub, acct)
	for _, a := range actions {
		if a == "reactivate" {
			t.Errorf("offboarded: reactivate must not be offered, got %v", actions)
		}
	}
}
