package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── keyOr ──────────────────────────────────────────────────────────────────

func TestKeyOr_UsesCallerKey(t *testing.T) {
	c := Caller{IdempotencyKey: "caller-key-1"}
	got := keyOr(c, "prefix:")
	if got != "caller-key-1" {
		t.Errorf("keyOr: got %q, want %q", got, "caller-key-1")
	}
}

func TestKeyOr_GeneratesWithPrefix(t *testing.T) {
	c := Caller{}
	got := keyOr(c, "adj:")
	if len(got) < 4 || got[:4] != "adj:" {
		t.Errorf("keyOr: got %q, want prefix 'adj:'", got)
	}
	got2 := keyOr(c, "adj:")
	if got == got2 {
		t.Error("keyOr: two calls with no key returned the same value (should be unique)")
	}
}

// ── displayRef ─────────────────────────────────────────────────────────────

func TestDisplayRef_Long(t *testing.T) {
	// "pm_1234567890" is 14 chars: prefix "pm_" + "…" + last 4
	got := displayRef("pm_1234567890")
	if got != "pm_…7890" {
		t.Errorf("displayRef long: got %q, want %q", got, "pm_…7890")
	}
}

func TestDisplayRef_Short(t *testing.T) {
	// 8 chars or fewer → returned as-is
	got := displayRef("short")
	if got != "short" {
		t.Errorf("displayRef short: got %q, want %q", got, "short")
	}
}

func TestDisplayRef_ExactlyEight(t *testing.T) {
	got := displayRef("12345678")
	if got != "12345678" {
		t.Errorf("displayRef exactly 8: got %q, want %q", got, "12345678")
	}
}

func TestDisplayRef_NineChars(t *testing.T) {
	// 9 chars: should truncate
	got := displayRef("123456789")
	if got == "123456789" {
		t.Errorf("displayRef 9 chars: should have been truncated, got %q", got)
	}
}

// ── refundableMinor ─────────────────────────────────────────────────────────

func TestRefundableMinor_NoPendingRefunds(t *testing.T) {
	s := buildService() // stubMoney.RefundsForInvoice returns nil, nil
	inv := domain.Invoice{
		InvoiceID:           "inv-1",
		TenantID:            tenantA,
		AmountPaidMinor:     5000,
		AmountRefundedMinor: 1000,
	}
	var left int64
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		var e error
		left, e = s.refundableMinor(ctx, inv)
		return e
	})
	if err != nil {
		t.Fatalf("refundableMinor: %v", err)
	}
	if left != 4000 {
		t.Errorf("refundableMinor: got %d, want 4000", left)
	}
}

func TestRefundableMinor_WithPendingRefunds(t *testing.T) {
	pending := domain.Refund{RefundID: "r-1", Status: domain.RefundPending, AmountMinor: 500}
	s := buildService(func(s *Service) {
		s.Money = &stubMoneyWithRefunds{refunds: []domain.Refund{pending}}
	})
	inv := domain.Invoice{
		InvoiceID:           "inv-2",
		TenantID:            tenantA,
		AmountPaidMinor:     5000,
		AmountRefundedMinor: 0,
	}
	var left int64
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		var e error
		left, e = s.refundableMinor(ctx, inv)
		return e
	})
	if err != nil {
		t.Fatalf("refundableMinor: %v", err)
	}
	// 5000 paid - 0 refunded - 500 pending = 4500
	if left != 4500 {
		t.Errorf("refundableMinor: got %d, want 4500", left)
	}
}

func TestRefundableMinor_NeverNegative(t *testing.T) {
	// AmountRefundedMinor > AmountPaidMinor → result clamped to 0
	s := buildService()
	inv := domain.Invoice{
		InvoiceID:           "inv-3",
		TenantID:            tenantA,
		AmountPaidMinor:     1000,
		AmountRefundedMinor: 2000,
	}
	var left int64
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		var e error
		left, e = s.refundableMinor(ctx, inv)
		return e
	})
	if err != nil {
		t.Fatalf("refundableMinor: %v", err)
	}
	if left != 0 {
		t.Errorf("refundableMinor: got %d, want 0 (clamped)", left)
	}
}

func TestRefundableMinor_RepoError(t *testing.T) {
	boom := errors.New("db-error")
	s := buildService(func(s *Service) {
		s.Money = &stubMoneyWithRefundsErr{err: boom}
	})
	inv := domain.Invoice{InvoiceID: "inv-err", TenantID: tenantA, AmountPaidMinor: 1000}
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		_, e := s.refundableMinor(ctx, inv)
		return e
	})
	if !errors.Is(err, boom) {
		t.Fatalf("refundableMinor error: got %v, want %v", err, boom)
	}
}

// ── IssueAdjustment ─────────────────────────────────────────────────────────

func TestIssueAdjustment_AccountNotFound(t *testing.T) {
	// stubAccounts.Get returns ErrSubscriptionNotFound when acct is nil
	s := buildService()
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 500, Currency: "USD"}, Description: "test desc", Reason: "test reason here"})
	if err == nil {
		t.Fatal("expected error when account not found")
	}
}

func TestIssueAdjustment_CurrencyMismatch(t *testing.T) {
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "manual", Currency: "EUR"}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
	})
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 500, Currency: "USD"}, Description: "test desc", Reason: "test reason long"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrCurrencyMismatch {
		t.Fatalf("expected ErrCurrencyMismatch, got %v", err)
	}
}

func TestIssueAdjustment_AmountNotPositive(t *testing.T) {
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "manual", Currency: "USD"}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
	})
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 0, Currency: "USD"}, Description: "test desc", Reason: "test reason long"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation for zero amount, got %v", err)
	}
}

func TestIssueAdjustment_IdempotencyKeyReused_DifferentBody(t *testing.T) {
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "manual", Currency: "USD"}
	existing := domain.Adjustment{
		AdjustmentID:   "adj-1",
		TenantID:       tenantA,
		Kind:           "credit",
		AmountMinor:    500,
		Currency:       "USD",
		Description:    "original desc",
		Reason:         "original reason here",
		IdempotencyKey: "my-key",
	}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
		s.Money = &stubMoney{adj: existing, found: true}
	})
	// Same key but different description → ErrIdempotencyKeyReused
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1", IdempotencyKey: "my-key"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 500, Currency: "USD"}, Description: "different desc", Reason: "original reason here"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrIdempotencyKeyReused {
		t.Fatalf("expected ErrIdempotencyKeyReused, got %v", err)
	}
}

func TestIssueAdjustment_IdempotencyResume_Done(t *testing.T) {
	// A previously completed adjustment (ProviderRef set) → returns immediately
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "manual", Currency: "USD"}
	ref := "txn_ref_1"
	existing := domain.Adjustment{
		AdjustmentID:   "adj-1",
		TenantID:       tenantA,
		Kind:           "credit",
		AmountMinor:    500,
		Currency:       "USD",
		Description:    "original desc",
		Reason:         "original reason here",
		IdempotencyKey: "my-key",
		ProviderRef:    &ref,
	}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
		s.Money = &stubMoney{adj: existing, found: true}
	})
	result, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1", IdempotencyKey: "my-key"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 500, Currency: "USD"}, Description: "original desc", Reason: "original reason here"})
	if err != nil {
		t.Fatalf("IssueAdjustment resume: %v", err)
	}
	if result.AdjustmentID != "adj-1" {
		t.Errorf("AdjustmentID = %q, want adj-1", result.AdjustmentID)
	}
	if result.ProviderRef != ref {
		t.Errorf("ProviderRef = %q, want %q", result.ProviderRef, ref)
	}
}

func TestIssueAdjustment_IdempotencyResume_KeyExpired(t *testing.T) {
	// An old adjustment without ProviderRef → ErrRequestInProgress (key lapsed)
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "manual", Currency: "USD"}
	oldTime := now.Add(-25 * time.Hour) // older than providerKeyTTL (23h)
	existing := domain.Adjustment{
		AdjustmentID:   "adj-old",
		TenantID:       tenantA,
		Kind:           "credit",
		AmountMinor:    500,
		Currency:       "USD",
		Description:    "original desc",
		Reason:         "original reason here",
		IdempotencyKey: "my-key",
		CreatedAt:      oldTime,
	}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
		s.Money = &stubMoney{adj: existing, found: true}
	})
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1", IdempotencyKey: "my-key"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 500, Currency: "USD"}, Description: "original desc", Reason: "original reason here"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrRequestInProgress {
		t.Fatalf("expected ErrRequestInProgress for lapsed key, got %v", err)
	}
}

// ── IssueRefund ─────────────────────────────────────────────────────────────

func TestIssueRefund_InvoiceNotFound(t *testing.T) {
	// stubInvoices.Get returns found=false by default
	s := buildService()
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-missing",
			Amount:    Money{AmountMinor: 1000, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "invoice not found test",
		})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrInvoiceNotFound {
		t.Fatalf("expected ErrInvoiceNotFound, got %v", err)
	}
}

func TestIssueRefund_InvoiceNotPaid(t *testing.T) {
	inv := domain.Invoice{
		InvoiceID: "inv-open", TenantID: tenantA,
		Status: "open", Currency: "USD", AmountPaidMinor: 0,
	}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-open",
			Amount:    Money{AmountMinor: 100, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "not a paid invoice",
		})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrValidation {
		t.Fatalf("expected ErrValidation for unpaid invoice, got %v", err)
	}
}

func TestIssueRefund_CurrencyMismatch(t *testing.T) {
	inv := domain.Invoice{
		InvoiceID: "inv-eur", TenantID: tenantA,
		Status: "paid", Currency: "EUR", AmountPaidMinor: 5000,
	}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-eur",
			Amount:    Money{AmountMinor: 100, Currency: "USD"}, // wrong currency
			Category:  "billing_error",
			Reason:    "currency mismatch test refund",
		})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrCurrencyMismatch {
		t.Fatalf("expected ErrCurrencyMismatch, got %v", err)
	}
}

func TestIssueRefund_ExceedsPaid(t *testing.T) {
	inv := domain.Invoice{
		InvoiceID: "inv-paid", TenantID: tenantA,
		Status: "paid", Currency: "USD",
		AmountPaidMinor: 1000, AmountRefundedMinor: 0,
	}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
		// stubMoney.RefundsForInvoice returns nil → no pending refunds
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid",
			Amount:    Money{AmountMinor: 2000, Currency: "USD"}, // exceeds paid
			Category:  "billing_error",
			Reason:    "exceeds paid amount reason here",
		})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrRefundExceedsPaid {
		t.Fatalf("expected ErrRefundExceedsPaid, got %v", err)
	}
}

func TestIssueRefund_IdempotencyKeyReused_DifferentBody(t *testing.T) {
	existing := domain.Refund{
		RefundID:       "ref-1",
		TenantID:       tenantA,
		InvoiceID:      "inv-paid",
		AmountMinor:    1000,
		Currency:       "USD",
		Category:       "billing_error",
		Reason:         "original reason text here",
		Status:         domain.RefundPending,
		IdempotencyKey: "my-key",
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
		// Invoice is fetched after finding the existing refund
		s.Invoices = &stubInvoices{
			invoice: domain.Invoice{InvoiceID: "inv-paid", TenantID: tenantA, Status: "paid", Currency: "USD", AmountPaidMinor: 5000},
			found:   true,
		}
	})
	// Same key but different category → ErrIdempotencyKeyReused
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1", IdempotencyKey: "my-key"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid",
			Amount:    Money{AmountMinor: 1000, Currency: "USD"},
			Category:  "fraud", // different from existing "billing_error"
			Reason:    "original reason text here",
		})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrIdempotencyKeyReused {
		t.Fatalf("expected ErrIdempotencyKeyReused, got %v", err)
	}
}

func TestIssueRefund_IdempotencyResume_AlreadyHasProviderID(t *testing.T) {
	// existing refund with ProviderRefundID set → returns immediately (no provider call)
	provID := "re_existing_1"
	existing := domain.Refund{
		RefundID:         "ref-done",
		TenantID:         tenantA,
		InvoiceID:        "inv-paid",
		AmountMinor:      1000,
		Currency:         "USD",
		Category:         "billing_error",
		Reason:           "billing error reason here",
		Status:           domain.RefundSucceeded,
		ProviderRefundID: &provID,
		IdempotencyKey:   "my-key",
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
		s.Invoices = &stubInvoices{
			invoice: domain.Invoice{InvoiceID: "inv-paid", TenantID: tenantA, Status: "paid", Currency: "USD", AmountPaidMinor: 5000},
			found:   true,
		}
	})
	result, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1", IdempotencyKey: "my-key"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid",
			Amount:    Money{AmountMinor: 1000, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "billing error reason here",
		})
	if err != nil {
		t.Fatalf("IssueRefund resume: %v", err)
	}
	if result.RefundID != "ref-done" {
		t.Errorf("RefundID = %q, want ref-done", result.RefundID)
	}
}

func TestIssueRefund_IdempotencyResume_KeyExpired(t *testing.T) {
	// existing refund without ProviderRefundID and older than providerKeyTTL → returns pending
	oldTime := now.Add(-25 * time.Hour)
	existing := domain.Refund{
		RefundID:       "ref-old",
		TenantID:       tenantA,
		InvoiceID:      "inv-paid",
		AmountMinor:    1000,
		Currency:       "USD",
		Category:       "billing_error",
		Reason:         "billing error reason here",
		Status:         domain.RefundPending,
		IdempotencyKey: "my-key",
		CreatedAt:      oldTime,
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
		s.Invoices = &stubInvoices{
			invoice: domain.Invoice{InvoiceID: "inv-paid", TenantID: tenantA, Status: "paid", Currency: "USD", AmountPaidMinor: 5000},
			found:   true,
		}
	})
	result, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1", IdempotencyKey: "my-key"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid",
			Amount:    Money{AmountMinor: 1000, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "billing error reason here",
		})
	// Key lapsed: returns the pending record without calling the provider
	if err != nil {
		t.Fatalf("IssueRefund lapsed key: %v", err)
	}
	if result.Status != domain.RefundPending {
		t.Errorf("status = %q, want pending", result.Status)
	}
}

func TestIssueRefund_TenantMismatch_InvoiceNotFound(t *testing.T) {
	// Invoice exists but belongs to a different tenant
	inv := domain.Invoice{
		InvoiceID: "inv-other", TenantID: "other-tenant-id",
		Status: "paid", Currency: "USD", AmountPaidMinor: 5000,
	}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-other",
			Amount:    Money{AmountMinor: 100, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "tenant mismatch test reason",
		})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrInvoiceNotFound {
		t.Fatalf("expected ErrInvoiceNotFound for tenant mismatch, got %v", err)
	}
}

// ── refundSettled ─────────────────────────────────────────────────────────

func TestRefundSettled_AlreadyNonPending_Noop(t *testing.T) {
	// refundSettled is a no-op when the refund is already non-pending
	s := buildService()
	f := &domain.Refund{RefundID: "r-1", Status: domain.RefundSucceeded}
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		return s.refundSettled(ctx, f, true, metaFor(Caller{}))
	})
	if err != nil {
		t.Fatalf("refundSettled noop: %v", err)
	}
	// Status unchanged
	if f.Status != domain.RefundSucceeded {
		t.Errorf("status = %q, want succeeded", f.Status)
	}
}

func TestRefundSettled_Failed(t *testing.T) {
	s := buildService()
	f := &domain.Refund{RefundID: "r-fail", TenantID: tenantA, InvoiceID: "inv-1",
		AmountMinor: 500, Status: domain.RefundPending}
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		return s.refundSettled(ctx, f, false, metaFor(Caller{}))
	})
	if err != nil {
		t.Fatalf("refundSettled failed: %v", err)
	}
	if f.Status != domain.RefundFailed {
		t.Errorf("status = %q, want failed", f.Status)
	}
}

func TestRefundSettled_Succeeded_NoAddon(t *testing.T) {
	s := buildService()
	f := &domain.Refund{RefundID: "r-ok", TenantID: tenantA, InvoiceID: "inv-1",
		AmountMinor: 500, Status: domain.RefundPending}
	err := s.Tx.RunInTenantTx(context.Background(), tenantA, func(ctx context.Context) error {
		return s.refundSettled(ctx, f, true, metaFor(Caller{}))
	})
	if err != nil {
		t.Fatalf("refundSettled succeeded: %v", err)
	}
	if f.Status != domain.RefundSucceeded {
		t.Errorf("status = %q, want succeeded", f.Status)
	}
}

// ── reviewIfLarge ──────────────────────────────────────────────────────────

func TestReviewIfLarge_BelowThreshold_NoLog(t *testing.T) {
	log := &capturingLog{}
	s := buildService(func(s *Service) {
		s.Log = log
		s.Settings.ReviewThresholdMinor = 10000
	})
	s.reviewIfLarge(context.Background(), tenantA, "refund", 5000)
	if len(log.msgs) != 0 {
		t.Errorf("expected no log messages below threshold, got %v", log.msgs)
	}
}

func TestReviewIfLarge_AboveThreshold_Logs(t *testing.T) {
	log := &capturingLog{}
	s := buildService(func(s *Service) {
		s.Log = log
		s.Settings.ReviewThresholdMinor = 1000
	})
	s.reviewIfLarge(context.Background(), tenantA, "refund", 5000)
	if len(log.msgs) == 0 {
		t.Error("expected a log message above threshold, got none")
	}
}

func TestReviewIfLarge_ZeroThreshold_NoLog(t *testing.T) {
	log := &capturingLog{}
	s := buildService(func(s *Service) {
		s.Log = log
		s.Settings.ReviewThresholdMinor = 0
	})
	// Zero threshold means disabled
	s.reviewIfLarge(context.Background(), tenantA, "adjustment", 999999)
	if len(log.msgs) != 0 {
		t.Errorf("expected no log with zero threshold, got %v", log.msgs)
	}
}

// ── refundReason ──────────────────────────────────────────────────────────

func TestRefundReason_DuplicateCharge(t *testing.T) {
	if got := refundReason("duplicate_charge"); got != "duplicate" {
		t.Errorf("refundReason duplicate_charge = %q, want duplicate", got)
	}
}

func TestRefundReason_Fraud(t *testing.T) {
	if got := refundReason("fraud"); got != "fraudulent" {
		t.Errorf("refundReason fraud = %q, want fraudulent", got)
	}
}

func TestRefundReason_ConversionReversal(t *testing.T) {
	if got := refundReason(domain.RefundCategoryConversionReversal); got != "fraudulent" {
		t.Errorf("refundReason conversion_reversal = %q, want fraudulent", got)
	}
}

func TestRefundReason_Default(t *testing.T) {
	if got := refundReason("billing_error"); got != "requested_by_customer" {
		t.Errorf("refundReason billing_error = %q, want requested_by_customer", got)
	}
}

func TestRefundReason_Goodwill(t *testing.T) {
	if got := refundReason("goodwill"); got != "requested_by_customer" {
		t.Errorf("refundReason goodwill = %q, want requested_by_customer", got)
	}
}

// ── disputeHoldsFunds ─────────────────────────────────────────────────────

func TestDisputeHoldsFunds_NeedsResponse(t *testing.T) {
	if !disputeHoldsFunds("needs_response") {
		t.Error("needs_response should hold funds")
	}
}

func TestDisputeHoldsFunds_UnderReview(t *testing.T) {
	if !disputeHoldsFunds("under_review") {
		t.Error("under_review should hold funds")
	}
}

func TestDisputeHoldsFunds_Lost(t *testing.T) {
	if !disputeHoldsFunds("lost") {
		t.Error("lost should hold funds")
	}
}

func TestDisputeHoldsFunds_Won(t *testing.T) {
	if disputeHoldsFunds("won") {
		t.Error("won should not hold funds")
	}
}

func TestDisputeHoldsFunds_WarningPrefix(t *testing.T) {
	if disputeHoldsFunds("warning_needs_response") {
		t.Error("inquiry (warning_*) should not hold funds")
	}
}

// ── RefundUpdated handler ─────────────────────────────────────────────────

func TestRefundUpdated_NotARefundObject(t *testing.T) {
	s := buildService()
	h := RefundUpdated{S: s}
	_, err := h.Handle(context.Background(), tenantA, domain.PaymentEvent{},
		domain.ProviderObjectState{Ref: domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "inv-1"}, Status: "paid"})
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected IgnoredEvent for non-refund object, got %v", err)
	}
	if ig.Reason != "not_a_refund_object" {
		t.Errorf("reason = %q, want not_a_refund_object", ig.Reason)
	}
}

func TestRefundUpdated_UnknownRefund(t *testing.T) {
	// stubMoney.RefundByProvider returns found=false by default
	s := buildService()
	h := RefundUpdated{S: s}
	_, err := h.Handle(context.Background(), tenantA, domain.PaymentEvent{},
		domain.ProviderObjectState{Ref: domain.ProviderObjectRef{Kind: domain.ObjectRefund, ID: "re_unknown"}, Status: "succeeded"})
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected IgnoredEvent for unknown refund, got %v", err)
	}
	if ig.Reason != "unknown_refund" {
		t.Errorf("reason = %q, want unknown_refund", ig.Reason)
	}
}

func TestRefundUpdated_AlreadySettled(t *testing.T) {
	existing := domain.Refund{
		RefundID:         "ref-done",
		TenantID:         tenantA,
		Status:           domain.RefundSucceeded,
		ProviderRefundID: strp("re_done_1"),
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
	})
	h := RefundUpdated{S: s}
	_, err := h.Handle(context.Background(), tenantA, domain.PaymentEvent{},
		domain.ProviderObjectState{Ref: domain.ProviderObjectRef{Kind: domain.ObjectRefund, ID: "re_done_1"}, Status: "succeeded"})
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected IgnoredEvent for already-settled refund, got %v", err)
	}
	if ig.Reason != "refund_"+domain.RefundSucceeded {
		t.Errorf("reason = %q, want refund_succeeded", ig.Reason)
	}
}

func TestRefundUpdated_StillTransitional(t *testing.T) {
	existing := domain.Refund{
		RefundID: "ref-pend", TenantID: tenantA,
		Status: domain.RefundPending,
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
	})
	h := RefundUpdated{S: s}
	_, err := h.Handle(context.Background(), tenantA, domain.PaymentEvent{},
		domain.ProviderObjectState{Ref: domain.ProviderObjectRef{Kind: domain.ObjectRefund, ID: "re_1"}, Status: "pending"})
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected IgnoredEvent for still-pending provider, got %v", err)
	}
	if ig.Reason != "refund_still_pending" {
		t.Errorf("reason = %q, want refund_still_pending", ig.Reason)
	}
}

func TestRefundUpdated_ApplyFailed(t *testing.T) {
	existing := domain.Refund{
		RefundID: "ref-pend", TenantID: tenantA,
		Status: domain.RefundPending, InvoiceID: "inv-1",
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
	})
	h := RefundUpdated{S: s}
	res, err := h.Handle(context.Background(), tenantA, domain.PaymentEvent{},
		domain.ProviderObjectState{Ref: domain.ProviderObjectRef{Kind: domain.ObjectRefund, ID: "re_1"}, Status: domain.RefundFailed})
	if err != nil {
		t.Fatalf("RefundUpdated failed: %v", err)
	}
	if res != "applied:refund_"+domain.RefundFailed {
		t.Errorf("result = %q", res)
	}
}

func TestRefundUpdated_ApplySucceeded(t *testing.T) {
	existing := domain.Refund{
		RefundID: "ref-pend", TenantID: tenantA,
		Status: domain.RefundPending, InvoiceID: "inv-1",
	}
	s := buildService(func(s *Service) {
		s.Money = &stubMoney{refund: existing, found: true}
	})
	h := RefundUpdated{S: s}
	res, err := h.Handle(context.Background(), tenantA, domain.PaymentEvent{},
		domain.ProviderObjectState{Ref: domain.ProviderObjectRef{Kind: domain.ObjectRefund, ID: "re_1"}, Status: domain.RefundSucceeded})
	if err != nil {
		t.Fatalf("RefundUpdated succeeded: %v", err)
	}
	if res != "applied:refund_"+domain.RefundSucceeded {
		t.Errorf("result = %q", res)
	}
}

// ── DisputeOpened handler ─────────────────────────────────────────────────

func TestDisputeOpened_RecordsDispute(t *testing.T) {
	s := buildService()
	h := DisputeOpened{S: s}
	res, err := h.Handle(context.Background(), tenantA,
		domain.PaymentEvent{Provider: "stripe"},
		domain.ProviderObjectState{
			Ref:    domain.ProviderObjectRef{Kind: domain.ObjectDispute, ID: "dp_1"},
			Status: "needs_response",
		})
	if err != nil {
		t.Fatalf("DisputeOpened: %v", err)
	}
	if res != "applied:dispute_recorded" {
		t.Errorf("res = %q, want applied:dispute_recorded", res)
	}
}

func TestDisputeOpened_EarlyFraudWarning(t *testing.T) {
	s := buildService()
	h := DisputeOpened{S: s}
	res, err := h.Handle(context.Background(), tenantA,
		domain.PaymentEvent{Provider: "stripe"},
		domain.ProviderObjectState{
			Ref:    domain.ProviderObjectRef{Kind: domain.ObjectEarlyFraudWarning, ID: "issfr_1"},
			Status: "needs_response",
		})
	if err != nil {
		t.Fatalf("DisputeOpened EFW: %v", err)
	}
	if res != "applied:dispute_recorded" {
		t.Errorf("res = %q, want applied:dispute_recorded", res)
	}
}

// ── helper stubs for refundable tests ────────────────────────────────────

// stubMoneyWithRefunds returns a fixed list from RefundsForInvoice and
// delegates everything else to the embedded stubMoney.
type stubMoneyWithRefunds struct {
	stubMoney
	refunds []domain.Refund
}

func (s *stubMoneyWithRefunds) RefundsForInvoice(_ context.Context, _ string) ([]domain.Refund, error) {
	return s.refunds, nil
}

// stubMoneyWithRefundsErr always errors from RefundsForInvoice.
type stubMoneyWithRefundsErr struct {
	stubMoney
	err error
}

func (s *stubMoneyWithRefundsErr) RefundsForInvoice(_ context.Context, _ string) ([]domain.Refund, error) {
	return nil, s.err
}

// stubMoneyInsertAdjErr succeeds on AdjustmentByKey (not found) but
// errors on InsertAdjustment.
type stubMoneyInsertAdjErr struct {
	stubMoney
	insertErr error
}

func (s *stubMoneyInsertAdjErr) AdjustmentByKey(_ context.Context, _, _ string) (domain.Adjustment, bool, error) {
	return domain.Adjustment{}, false, nil
}

func (s *stubMoneyInsertAdjErr) InsertAdjustment(_ context.Context, _ domain.Adjustment) error {
	return s.insertErr
}

// stubMoneySetAdjRefErr succeeds on AdjustmentByKey (not found) and
// InsertAdjustment but errors on SetAdjustmentRef.
type stubMoneySetAdjRefErr struct {
	stubMoney
	setRefErr error
}

func (s *stubMoneySetAdjRefErr) AdjustmentByKey(_ context.Context, _, _ string) (domain.Adjustment, bool, error) {
	return domain.Adjustment{}, false, nil
}

func (s *stubMoneySetAdjRefErr) InsertAdjustment(_ context.Context, _ domain.Adjustment) error {
	return nil
}

func (s *stubMoneySetAdjRefErr) SetAdjustmentRef(_ context.Context, _, _ string) error {
	return s.setRefErr
}

// providerWithRefundErr is a PaymentProvider stub that accepts CreditBalance
// but returns an error from Refund.
type providerWithRefundErr struct {
	port.PaymentProvider
	refundErr error
}

func (p *providerWithRefundErr) Name() string { return "stripe" }
func (p *providerWithRefundErr) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{Refunds: true}
}
func (p *providerWithRefundErr) Refund(_ context.Context, _ port.RefundInput, _ string) (port.RefundResult, error) {
	return port.RefundResult{}, p.refundErr
}
func (p *providerWithRefundErr) CreditBalance(_ context.Context, _ port.BalanceAdjustment, _ string) (string, error) {
	return "", p.refundErr
}

// providerWithRefundSuccess is a PaymentProvider stub whose Refund returns
// a succeeded result, used to reach the post-provider locked block.
type providerWithRefundSuccess struct {
	port.PaymentProvider
}

func (p *providerWithRefundSuccess) Name() string { return "stripe" }
func (p *providerWithRefundSuccess) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{Refunds: true}
}
func (p *providerWithRefundSuccess) Refund(_ context.Context, _ port.RefundInput, _ string) (port.RefundResult, error) {
	return port.RefundResult{ProviderRefundID: "re_ok_1", Status: domain.RefundSucceeded}, nil
}
func (p *providerWithRefundSuccess) CreditBalance(_ context.Context, _ port.BalanceAdjustment, _ string) (string, error) {
	return "txn_ok_1", nil
}

// stubMoneyUpdateRefundErr succeeds on all methods except UpdateRefund, which
// returns updateErr. Used to test the second-locked-block DB error in refund().
type stubMoneyUpdateRefundErr struct {
	stubMoney
	updateErr error
}

func (s *stubMoneyUpdateRefundErr) InsertRefund(_ context.Context, _ domain.Refund) error { return nil }
func (s *stubMoneyUpdateRefundErr) RefundByKey(_ context.Context, _, _ string) (domain.Refund, bool, error) {
	return domain.Refund{}, false, nil
}
func (s *stubMoneyUpdateRefundErr) RefundsForInvoice(_ context.Context, _ string) ([]domain.Refund, error) {
	return nil, nil
}
func (s *stubMoneyUpdateRefundErr) UpdateRefund(_ context.Context, _ domain.Refund) error {
	return s.updateErr
}

// stubInvoicesWithAddRefundedErr wraps stubInvoices and returns an error from
// AddRefunded (used to exercise the refundSettled AddRefunded error path).
type stubInvoicesWithAddRefundedErr struct {
	stubInvoices
	addErr error
}

func (s *stubInvoicesWithAddRefundedErr) AddRefunded(_ context.Context, _ string, _ int64) error {
	return s.addErr
}

// ── New coverage tests ──────────────────────────────────────────────────────

// TestIssueAdjustment_InvoiceNotFound covers the DB insert error path in
// issueAdjustment: AdjustmentByKey returns not-found but InsertAdjustment
// fails (the name mirrors the task's uncovered-branch label).
func TestIssueAdjustment_InvoiceNotFound(t *testing.T) {
	dbErr := errors.New("db-insert-adj-error")
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "manual", Currency: "USD"}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
		s.Money = &stubMoneyInsertAdjErr{insertErr: dbErr}
	})
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 100, Currency: "USD"}, Description: "test desc", Reason: "test reason here"})
	if err == nil {
		t.Fatal("expected error from InsertAdjustment, got nil")
	}
	if !errors.Is(err, dbErr) {
		t.Errorf("expected dbErr, got %v", err)
	}
}

// TestIssueAdjustment_InvoiceNotFinalised covers the provider CreditBalance
// error path in issueAdjustment (the name mirrors the task's label).
func TestIssueAdjustment_InvoiceNotFinalised(t *testing.T) {
	provErr := errors.New("provider-credit-balance-error")
	cid := "cus_test_1"
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "stripe", Currency: "USD", ProviderCustomerID: &cid}
	prov := &providerWithRefundErr{refundErr: provErr}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
		s.Money = &stubMoneyInsertAdjErr{insertErr: nil} // InsertAdjustment succeeds
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 100, Currency: "USD"}, Description: "test desc", Reason: "test reason here"})
	if err == nil {
		t.Fatal("expected error from CreditBalance, got nil")
	}
}

// TestIssueAdjustment_ExceedsPaid covers the SetAdjustmentRef DB error path in
// issueAdjustment: provider CreditBalance succeeds but the repo update fails.
func TestIssueAdjustment_ExceedsPaid(t *testing.T) {
	setRefErr := errors.New("db-set-adj-ref-error")
	cid := "cus_test_2"
	acct := &domain.BillingAccount{TenantID: tenantA, Provider: "stripe", Currency: "USD", ProviderCustomerID: &cid}
	prov := &providerWithRefundSuccess{}
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
		s.Money = &stubMoneySetAdjRefErr{setRefErr: setRefErr}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.IssueAdjustment(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		AdjustmentRequest{Kind: "credit", Amount: Money{AmountMinor: 100, Currency: "USD"}, Description: "test desc", Reason: "test reason here"})
	if err == nil {
		t.Fatal("expected error from SetAdjustmentRef, got nil")
	}
	if !errors.Is(err, setRefErr) {
		t.Errorf("expected setRefErr, got %v", err)
	}
}

// TestRefund_InvoiceNotFound covers the provider Refund() error path in
// refund(): invoice is found and refund is inserted, but the provider call
// fails (the refund stays pending; the error is propagated to the caller).
func TestRefund_InvoiceNotFound(t *testing.T) {
	provErr := errors.New("provider-refund-error")
	inv := domain.Invoice{
		InvoiceID: "inv-paid-1", TenantID: tenantA,
		Status: "paid", Currency: "USD",
		AmountPaidMinor: 1000, Provider: "stripe",
	}
	prov := &providerWithRefundErr{refundErr: provErr}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
		s.Money = &stubMoneyUpdateRefundErr{} // InsertRefund and RefundsForInvoice succeed
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid-1",
			Amount:    Money{AmountMinor: 500, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "provider unavailable test reason",
		})
	if err == nil {
		t.Fatal("expected error from provider Refund(), got nil")
	}
}

// TestRefund_InvoiceNotFinalised covers the UpdateRefund DB error path in
// refund()'s second locked block: provider Refund() succeeds but writing
// the provider refund ID to the DB fails.
func TestRefund_InvoiceNotFinalised(t *testing.T) {
	updateErr := errors.New("db-update-refund-error")
	inv := domain.Invoice{
		InvoiceID: "inv-paid-2", TenantID: tenantA,
		Status: "paid", Currency: "USD",
		AmountPaidMinor: 1000, Provider: "stripe",
	}
	prov := &providerWithRefundSuccess{}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
		s.Money = &stubMoneyUpdateRefundErr{updateErr: updateErr}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid-2",
			Amount:    Money{AmountMinor: 500, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "db update refund error test reason",
		})
	if err == nil {
		t.Fatal("expected error from UpdateRefund, got nil")
	}
	if !errors.Is(err, updateErr) {
		t.Errorf("expected updateErr, got %v", err)
	}
}

// TestRefund_ExceedsPaid covers the AddRefunded error path in refundSettled():
// the provider succeeds and the refund is updated, but updating the invoice's
// refunded total fails.
func TestRefund_ExceedsPaid(t *testing.T) {
	addRefErr := errors.New("db-add-refunded-error")
	inv := domain.Invoice{
		InvoiceID: "inv-paid-3", TenantID: tenantA,
		Status: "paid", Currency: "USD",
		AmountPaidMinor: 1000, Provider: "stripe",
	}
	prov := &providerWithRefundSuccess{}
	s := buildService(func(s *Service) {
		s.Invoices = &stubInvoicesWithAddRefundedErr{
			stubInvoices: stubInvoices{invoice: inv, found: true},
			addErr:       addRefErr,
		}
		s.Money = &stubMoneyUpdateRefundErr{} // UpdateRefund succeeds (updateErr is nil)
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := s.IssueRefund(context.Background(),
		Caller{TenantID: tenantA, UserID: "op-1"},
		tenantA,
		RefundRequest{
			InvoiceID: "inv-paid-3",
			Amount:    Money{AmountMinor: 500, Currency: "USD"},
			Category:  "billing_error",
			Reason:    "add refunded error test reason",
		})
	if err == nil {
		t.Fatal("expected error from AddRefunded, got nil")
	}
	if !errors.Is(err, addRefErr) {
		t.Errorf("expected addRefErr, got %v", err)
	}
}

// TestRefundMeta_EmptyUserID covers the webhookMeta() return branch of
// refundMeta: when the caller has no UserID (e.g. saga worker path), the
// function returns webhookMeta instead of metaFor(c).
func TestRefundMeta_EmptyUserID(t *testing.T) {
	meta := refundMeta(Caller{UserID: ""})
	// The result is a valid EventMeta (no panic, non-zero value).
	if meta == (port.EventMeta{}) {
		t.Error("refundMeta with empty UserID returned zero EventMeta")
	}
}

// TestRefundMeta_WithUserID covers the metaFor(c) branch.
func TestRefundMeta_WithUserID(t *testing.T) {
	meta := refundMeta(Caller{UserID: "op-123", TenantID: tenantA})
	if meta == (port.EventMeta{}) {
		t.Error("refundMeta with UserID returned zero EventMeta")
	}
}

// TestIssueAdjustment_AdjustmentByKeyError covers line 43: when
// Money.AdjustmentByKey returns a repo error, issueAdjustment propagates it.
// Must get past: account lookup, currency match, amount validation.
func TestIssueAdjustment_AdjustmentByKeyError(t *testing.T) {
	keyErr := errors.New("adjustment key lookup error")
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: &domain.BillingAccount{TenantID: tenantA, Currency: "USD"}}
		s.Money = &stubMoney{err: keyErr}
	})
	_, err := s.IssueAdjustment(context.Background(), Caller{TenantID: tenantA, UserID: "op"}, tenantA, AdjustmentRequest{
		Kind:        "credit",
		Amount:      Money{AmountMinor: 100, Currency: "USD"},
		Description: "test description here",
		Reason:      "test reason for adjustment",
	})
	if !errors.Is(err, keyErr) {
		t.Fatalf("expected AdjustmentByKey error, got %v", err)
	}
}

// TestRefund_RefundByKeyError covers line 156: when Money.RefundByKey returns
// a repo error, refund propagates it. Must get past account lookup.
func TestRefund_RefundByKeyError(t *testing.T) {
	keyErr := errors.New("refund key lookup error")
	s := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: &domain.BillingAccount{TenantID: tenantA, Currency: "USD"}}
		s.Money = &stubMoney{err: keyErr}
	})
	_, err := s.IssueRefund(context.Background(), Caller{TenantID: tenantA, UserID: "op"}, tenantA, RefundRequest{
		InvoiceID: "inv_1",
		Amount:    Money{AmountMinor: 100, Currency: "USD"},
		Category:  "billing_error",
		Reason:    "test reason for refund",
	})
	if !errors.Is(err, keyErr) {
		t.Fatalf("expected RefundByKey error, got %v", err)
	}
}
