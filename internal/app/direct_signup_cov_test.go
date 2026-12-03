package app

import (
	"context"
	"errors"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// TestAuthorizeAndCharge_ProviderNotConfigured exercises the first provider
// lookup in AuthorizeAndCharge (ForNewAccount fails): confirms the error is
// surfaced before any DB work is attempted.
func TestAuthorizeAndCharge_ProviderNotConfigured(t *testing.T) {
	provErr := errors.New("no_provider")
	s := buildService(func(s *Service) {
		s.Providers = &stubRegistry{err: provErr}
	})
	_, err := s.AuthorizeAndCharge(context.Background(), Caller{}, AuthorizeChargeRequest{
		TenantID:         tenantA,
		PlanCode:         "starter",
		LicensedSeats:    5,
		PaymentMethodRef: "pm_test",
	})
	if err == nil {
		t.Fatal("expected error when provider not configured")
	}
	if !errors.Is(err, provErr) {
		t.Fatalf("err = %v, want wrapped provErr", err)
	}
}

// TestAuthorizeAndCharge_ProviderLacksCapabilities verifies that a provider
// that cannot charge off-session (manual provider default) returns
// ErrProviderOperationUnsupported (the capabilities check in §8.3).
func TestAuthorizeAndCharge_ProviderLacksCapabilities(t *testing.T) {
	// manualProvider (the buildService default) has OffSessionCharges=false and
	// RecurringSubscriptions=false, so ForNewAccount returning it triggers the
	// capability guard.
	//
	// The fakeProvider in webhook_processor_test.go embeds port.PaymentProvider
	// and only overrides FetchCurrent; its Capabilities() returns the zero
	// value (all false).  Use it here.
	s := buildService(func(s *Service) {
		s.Providers = &stubRegistry{prov: &noCapProvider{}}
	})
	_, err := s.AuthorizeAndCharge(context.Background(), Caller{}, AuthorizeChargeRequest{
		TenantID:         tenantA,
		PlanCode:         "starter",
		LicensedSeats:    5,
		PaymentMethodRef: "pm_test",
	})
	if err == nil {
		t.Fatal("expected error for provider without off-session capability")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrProviderOperationUnsupported {
		t.Fatalf("expected ErrProviderOperationUnsupported, got %v", de.Code)
	}
}

// TestAuthorizeAndCharge_AlreadyExistsLiveSubscription verifies that when a
// live non-incomplete subscription already exists for the tenant,
// AuthorizeAndCharge returns ErrSubscriptionAlreadyExists.
func TestAuthorizeAndCharge_AlreadyExistsLiveSubscription(t *testing.T) {
	// capableProvider passes the capability guard; the code returns before
	// calling any other provider method (the subscription already exists).
	capProv := &capableProvider{}

	existingSub := domain.Subscription{
		BillingSubscriptionID: "sub-existing",
		TenantID:              tenantA,
		Status:                domain.StatusActive, // not incomplete → alreadyExists
		Origin:                domain.OriginDirectSignup,
	}
	s := buildService(func(s *Service) {
		s.Providers = &stubRegistry{prov: capProv}
		s.Subs = &stubSubs{sub: &existingSub}
	})
	_, err := s.AuthorizeAndCharge(context.Background(), Caller{}, AuthorizeChargeRequest{
		TenantID:         tenantA,
		PlanCode:         "starter",
		LicensedSeats:    5,
		PaymentMethodRef: "pm_test",
	})
	if err == nil {
		t.Fatal("expected error when active subscription exists")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrSubscriptionAlreadyExists {
		t.Fatalf("expected ErrSubscriptionAlreadyExists, got %v", de.Code)
	}
}

// TestDeclineReasonMapping exercises the declineReason helper covering the
// explicit mapping table and the default "other" fallback.
func TestDeclineReasonMapping(t *testing.T) {
	cases := []struct {
		code string
		want string
	}{
		{"card_declined", "card_declined"},
		{"generic_decline", "card_declined"},
		{"insufficient_funds", "insufficient_funds"},
		{"expired_card", "expired_card"},
		{"incorrect_cvc", "incorrect_cvc"},
		{"processing_error", "processing_error"},
		{"authentication_required", "authentication_failed"},
		{"authentication_failed", "authentication_failed"},
		{"CARD_DECLINED", "card_declined"}, // case-insensitive
		{"unknown_code", "other"},
		{"", "other"},
	}
	for _, c := range cases {
		got := declineReason(c.code)
		if got != c.want {
			t.Errorf("declineReason(%q) = %q, want %q", c.code, got, c.want)
		}
	}
}

// TestAlreadyExistsError verifies the alreadyExists helper produces the
// expected error code and carries the subscription id.
func TestAlreadyExistsError(t *testing.T) {
	err := alreadyExists("sub-123")
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError, got %T: %v", err, err)
	}
	if de.Code != domain.ErrSubscriptionAlreadyExists {
		t.Fatalf("expected ErrSubscriptionAlreadyExists, got %v", de.Code)
	}
	if de.Extensions["billing_subscription_id"] != "sub-123" {
		t.Fatalf("expected billing_subscription_id=sub-123, got %v", de.Extensions)
	}
}

// TestNonEmptyHelper covers the nonEmpty utility used by AuthorizeAndCharge to
// store optional string fields.
func TestNonEmptyHelper(t *testing.T) {
	if nonEmpty("") != nil {
		t.Error("nonEmpty(\"\") should return nil")
	}
	p := nonEmpty("hello")
	if p == nil || *p != "hello" {
		t.Errorf("nonEmpty(\"hello\") = %v, want &\"hello\"", p)
	}
}

// capableProvider wraps a port.PaymentProvider and reports that it supports
// both off-session charges and recurring subscriptions.
type capableProvider struct {
	port.PaymentProvider
}

func (c *capableProvider) Name() string {
	return "stripe"
}

func (c *capableProvider) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{OffSessionCharges: true, RecurringSubscriptions: true}
}

// noCapProvider wraps a port.PaymentProvider and reports no capabilities
// (OffSessionCharges=false, RecurringSubscriptions=false).
type noCapProvider struct {
	port.PaymentProvider
}

func (n *noCapProvider) Name() string           { return "stripe" }
func (n *noCapProvider) AdapterVersion() string { return "1.0.0+test" }
func (n *noCapProvider) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{}
}
