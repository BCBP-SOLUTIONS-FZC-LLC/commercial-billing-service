package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// TestAddPlanPrice_ManualProvider verifies that AddPlanPrice succeeds for a
// "manual" provider (which skips the external price-verification call) when
// the Admin repo is healthy.
func TestAddPlanPrice_ManualProvider(t *testing.T) {
	s := buildService()
	_, err := s.AddPlanPrice(context.Background(), Caller{UserID: "op-1"}, PlanPriceRequest{
		Plan:            "starter",
		Interval:        "month",
		Currency:        "USD",
		UnitAmountMinor: 1000,
		Provider:        "manual",
		ProviderPriceID: "",
		EffectiveFrom:   time.Now().UTC(),
		Reason:          "initial price entry",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestAddPlanPrice_StripeProviderNotLoaded verifies that AddPlanPrice returns
// an error when the provider is "stripe" but the registry has no loaded
// stripe provider.
func TestAddPlanPrice_StripeProviderNotLoaded(t *testing.T) {
	s := buildService(func(s *Service) {
		// stubRegistry with prov=nil → Loaded returns false.
		s.Providers = &stubRegistry{prov: nil}
	})
	_, err := s.AddPlanPrice(context.Background(), Caller{UserID: "op-1"}, PlanPriceRequest{
		Plan:            "starter",
		Interval:        "month",
		Currency:        "USD",
		UnitAmountMinor: 1000,
		Provider:        "stripe",
		ProviderPriceID: "price_123",
		EffectiveFrom:   time.Now().UTC(),
		Reason:          "initial price entry",
	})
	if err == nil {
		t.Fatal("expected error when stripe provider is not loaded, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrProviderNotEnabled {
		t.Fatalf("expected ErrProviderNotEnabled, got %v", err)
	}
}

// TestReplayWebhookEvent_NotFound verifies that ReplayWebhookEvent returns a
// non-nil error with ErrLedgerEventNotFound when the ledger has no matching
// entry (ReplayLedger returns found=false).
func TestReplayWebhookEvent_NotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{found: false}
	})
	err := s.ReplayWebhookEvent(
		context.Background(),
		Caller{UserID: "op-2"},
		"stripe",
		"evt_missing",
		OperatorReason{Reason: "manual retry"},
	)
	if err == nil {
		t.Fatal("expected error when ledger event not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrLedgerEventNotFound {
		t.Fatalf("expected ErrLedgerEventNotFound, got %v", err)
	}
}

// TestDisposeHeldInvoice_InvoiceNotFound verifies that DisposeHeldInvoice
// returns ErrInvoiceNotFound when the invoice repo reports found=false.
func TestDisposeHeldInvoice_InvoiceNotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{found: false}
		// subsWithLatest is defined in conversion_cov_test.go (same package).
		s.Subs = &subsWithLatest{stubSubs: &stubSubs{}}
	})
	_, err := s.DisposeHeldInvoice(
		context.Background(),
		Caller{UserID: "op-3"},
		tenantA,
		"inv-missing",
		DispositionRequest{Action: "void", Reason: "not needed"},
	)
	if err == nil {
		t.Fatal("expected error when invoice not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrInvoiceNotFound {
		t.Fatalf("expected ErrInvoiceNotFound, got %v", err)
	}
}

// TestReviewCertification_NotFound verifies that ReviewCertification returns
// ErrCertificationNotFound when no cert with the given id exists.
func TestReviewCertification_NotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{found: false}
	})
	_, err := s.ReviewCertification(
		context.Background(),
		Caller{UserID: "reviewer-1"},
		"cert-id-missing",
		ReviewRequest{Decision: "approve", Reason: "looks good"},
	)
	if err == nil {
		t.Fatal("expected error when certification not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrCertificationNotFound {
		t.Fatalf("expected ErrCertificationNotFound, got %v", err)
	}
}

// TestRevokeCertification_NotActive verifies that RevokeCertification returns
// ErrCertificationNotActive when the cert exists but is not in the "passed"
// state (here it is "pending_review").
func TestRevokeCertification_NotActive(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{
			found: true,
			cert:  domain.Certification{ID: "cert-1", Status: domain.CertPendingReview},
		}
	})
	_, err := s.RevokeCertification(
		context.Background(),
		Caller{UserID: "op-4"},
		"cert-1",
		OperatorReason{Reason: "revoke for testing"},
	)
	if err == nil {
		t.Fatal("expected error when cert is not in passed status, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrCertificationNotActive {
		t.Fatalf("expected ErrCertificationNotActive, got %v", err)
	}
}

// TestReviewCertification_NotPending verifies that ReviewCertification returns
// ErrCertificationNotPending when the cert exists but its status is not
// "pending_review" (here it is "passed").
func TestReviewCertification_NotPending(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{
			found: true,
			cert:  domain.Certification{ID: "cert-2", Status: domain.CertPassed, CertifiedBy: "submitter-1"},
		}
	})
	_, err := s.ReviewCertification(
		context.Background(),
		Caller{UserID: "reviewer-2"},
		"cert-2",
		ReviewRequest{Decision: "approve", Reason: "looks good"},
	)
	if err == nil {
		t.Fatal("expected error when cert is not pending review, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrCertificationNotPending {
		t.Fatalf("expected ErrCertificationNotPending, got %v", err)
	}
}

// TestReviewCertification_SelfReview verifies that ReviewCertification returns
// ErrSelfReviewNotAllowed when the reviewer is the same user who submitted the
// certification run (BIL-PROV-4).
func TestReviewCertification_SelfReview(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{
			found: true,
			cert:  domain.Certification{ID: "cert-3", Status: domain.CertPendingReview, CertifiedBy: "user-same"},
		}
	})
	_, err := s.ReviewCertification(
		context.Background(),
		Caller{UserID: "user-same"},
		"cert-3",
		ReviewRequest{Decision: "approve", Reason: "self-approve attempt"},
	)
	if err == nil {
		t.Fatal("expected error when submitter tries to review their own cert, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrSelfReviewNotAllowed {
		t.Fatalf("expected ErrSelfReviewNotAllowed, got %v", err)
	}
}

// stubAdminReviewError embeds stubAdmin but overrides ReviewCertification to
// return an error, while Certification itself succeeds.
type stubAdminReviewError struct {
	*stubAdmin
	reviewErr error
}

func (s *stubAdminReviewError) ReviewCertification(_ context.Context, _ string, _ domain.CertificationStatus, _, _ string, _ time.Time) (domain.Certification, error) {
	return domain.Certification{}, s.reviewErr
}

// TestReviewCertification_UpdateError verifies that ReviewCertification
// propagates the error returned by Admin.ReviewCertification (the update step)
// even when the cert is found and all pre-checks pass.
func TestReviewCertification_UpdateError(t *testing.T) {
	updateErr := errors.New("db write failed")
	base := &stubAdmin{
		found: true,
		cert:  domain.Certification{ID: "cert-4", Status: domain.CertPendingReview, CertifiedBy: "submitter-2"},
	}
	s := buildService(func(s *Service) {
		s.Admin = &stubAdminReviewError{stubAdmin: base, reviewErr: updateErr}
	})
	_, err := s.ReviewCertification(
		context.Background(),
		Caller{UserID: "reviewer-3"},
		"cert-4",
		ReviewRequest{Decision: "approve", Reason: "db will fail"},
	)
	if err == nil {
		t.Fatal("expected error when Admin.ReviewCertification returns error, got nil")
	}
	if !errors.Is(err, updateErr) {
		t.Fatalf("expected db write error to propagate, got %v", err)
	}
}

// TestRevokeCertification_NotFound verifies that RevokeCertification returns
// ErrCertificationNotFound when no cert with the given id exists.
func TestRevokeCertification_NotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{found: false}
	})
	_, err := s.RevokeCertification(
		context.Background(),
		Caller{UserID: "op-5"},
		"cert-id-missing",
		OperatorReason{Reason: "no such cert"},
	)
	if err == nil {
		t.Fatal("expected error when certification not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrCertificationNotFound {
		t.Fatalf("expected ErrCertificationNotFound, got %v", err)
	}
}

// TestReplayWebhookEvent_EventNotFound verifies that ReplayWebhookEvent returns
// ErrLedgerEventNotFound when Admin.ReplayLedger reports found=false (the ledger
// has no matching entry for the given provider event ID).
func TestReplayWebhookEvent_EventNotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Admin = &stubAdmin{found: false}
	})
	err := s.ReplayWebhookEvent(
		context.Background(),
		Caller{UserID: "op-6"},
		"stripe",
		"evt_not_in_ledger",
		OperatorReason{Reason: "reprocess"},
	)
	if err == nil {
		t.Fatal("expected error when ledger event not found, got nil")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrLedgerEventNotFound {
		t.Fatalf("expected ErrLedgerEventNotFound, got %v", err)
	}
}
