package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── SeatInvoicePaid ───────────────────────────────────────────────────────────

// TestSeatInvoicePaid_NoMatchingPurchase_NoNextHandler verifies that when no
// seat purchase matches the invoice and there is no Next handler, the event is
// reported as ignored:no_handler (BIL-PAY-6 fallthrough).
func TestSeatInvoicePaid_NoMatchingPurchase_NoNextHandler(t *testing.T) {
	s := buildService(func(s *Service) {
		// No seat purchase matches by invoice id (found=false).
		s.SeatPurchases = &stubSeatPurchases{found: false}
		// Subs.Live returns not-found, so seatByProrationInvoice also yields nothing.
		s.Subs = &stubSubs{sub: nil}
	})
	h := SeatInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{
		Provider: "stripe", ProviderEventID: "evt_1",
		EventType: "invoice.paid", Kind: domain.KindInvoicePaid,
		ProviderCreatedAt: now,
	}
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_1"},
		Status: "paid",
		Fields: map[string]any{
			"amount_paid_minor": int64(1000),
			"currency":          "usd",
		},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected error from Handle")
	}
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected *port.IgnoredEvent, got %T: %v", err, err)
	}
	if ig.Reason != "no_handler" {
		t.Fatalf("IgnoredEvent.Reason = %q, want %q", ig.Reason, "no_handler")
	}
}

// TestSeatInvoicePaid_NoMatchingPurchase_DelegatesToNext verifies that when no
// seat purchase matches but a Next handler is set, the event is passed on.
func TestSeatInvoicePaid_NoMatchingPurchase_DelegatesToNext(t *testing.T) {
	s := buildService(func(s *Service) {
		s.SeatPurchases = &stubSeatPurchases{found: false}
		s.Subs = &stubSubs{sub: nil}
	})
	nextCalled := false
	next := handlerFunc(func(_ context.Context, _ string, _ domain.PaymentEvent, _ domain.ProviderObjectState) (string, error) {
		nextCalled = true
		return "applied:next", nil
	})
	h := SeatInvoicePaid{S: s, Next: next}
	ev := domain.PaymentEvent{ProviderCreatedAt: now}
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_2"},
		Status: "paid",
	}
	outcome, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !nextCalled {
		t.Fatal("Next handler was not called")
	}
	if outcome != "applied:next" {
		t.Fatalf("outcome = %q, want %q", outcome, "applied:next")
	}
}

// TestSeatInvoicePaid_AlreadySettled_Idempotent verifies that a closed
// (non-open) seat purchase is ignored rather than re-settled.
func TestSeatInvoicePaid_AlreadySettled_Idempotent(t *testing.T) {
	confirmedPurchase := domain.SeatPurchase{
		PurchaseID:  "pur-1",
		TenantID:    tenantA,
		Status:      domain.PurchaseConfirmed, // not open
		AmountMinor: 1000,
		Currency:    "USD",
	}
	s := buildService(func(s *Service) {
		s.SeatPurchases = &stubSeatPurchases{purchase: confirmedPurchase, found: true}
	})
	h := SeatInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{ProviderCreatedAt: now}
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_3"},
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(1000), "currency": "usd"},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected ignored error for already-settled purchase")
	}
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected *port.IgnoredEvent, got %T: %v", err, err)
	}
	if ig.Reason != "purchase_"+string(domain.PurchaseConfirmed) {
		t.Fatalf("IgnoredEvent.Reason = %q, want %q", ig.Reason, "purchase_"+string(domain.PurchaseConfirmed))
	}
}

// TestSeatInvoicePaid_AmountMismatch_Parked verifies that when the invoice
// amount does not match the purchase amount, BIL-PAY-7 parks the event and a
// *port.ParkedEvent error is returned.
func TestSeatInvoicePaid_AmountMismatch_Parked(t *testing.T) {
	openPurchase := domain.SeatPurchase{
		PurchaseID:  "pur-amt",
		TenantID:    tenantA,
		Status:      domain.PurchasePendingPayment, // open
		AmountMinor: 2000,
		Currency:    "USD",
		SeatsAfter:  10,
	}
	s := buildService(func(s *Service) {
		s.SeatPurchases = &stubSeatPurchases{purchase: openPurchase, found: true}
		s.Log = &capturingLog{}
	})
	h := SeatInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{
		ProviderEventID:   "evt_mismatch",
		EventType:         "invoice.paid",
		ProviderCreatedAt: now,
	}
	// Invoice paid for 1000 minor, not the 2000 the purchase expects.
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_mismatch"},
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(1000), "currency": "usd"},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected ParkedEvent for amount mismatch")
	}
	var parked *port.ParkedEvent
	if !errors.As(err, &parked) {
		t.Fatalf("expected *port.ParkedEvent, got %T: %v", err, err)
	}
	if parked.Reason != "invoice_amount_mismatch" {
		t.Fatalf("ParkedEvent.Reason = %q, want %q", parked.Reason, "invoice_amount_mismatch")
	}
}

// TestSeatInvoicePaid_CurrencyMismatch_Parked verifies that a matching amount
// but wrong currency still parks the event (BIL-PAY-7).
func TestSeatInvoicePaid_CurrencyMismatch_Parked(t *testing.T) {
	openPurchase := domain.SeatPurchase{
		PurchaseID:  "pur-cur",
		TenantID:    tenantA,
		Status:      domain.PurchasePendingPayment,
		AmountMinor: 1000,
		Currency:    "EUR",
		SeatsAfter:  5,
	}
	s := buildService(func(s *Service) {
		s.SeatPurchases = &stubSeatPurchases{purchase: openPurchase, found: true}
		s.Log = &capturingLog{}
	})
	h := SeatInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{ProviderCreatedAt: now}
	// Invoice is in USD, purchase is in EUR.
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_cur"},
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(1000), "currency": "usd"},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected ParkedEvent for currency mismatch")
	}
	var parked *port.ParkedEvent
	if !errors.As(err, &parked) {
		t.Fatalf("expected *port.ParkedEvent, got %T: %v", err, err)
	}
	if parked.Reason != "invoice_amount_mismatch" {
		t.Fatalf("ParkedEvent.Reason = %q, want %q", parked.Reason, "invoice_amount_mismatch")
	}
}

// ── AddonInvoicePaid ──────────────────────────────────────────────────────────

// TestAddonInvoicePaid_NoMatchingPurchase_NoNextHandler verifies that when no
// add-on purchase matches by invoice id or metadata and Next is nil, the event
// is ignored with reason no_handler.
func TestAddonInvoicePaid_NoMatchingPurchase_NoNextHandler(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Addons = &stubAddons{found: false}
	})
	h := AddonInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{ProviderCreatedAt: now}
	// No metadata purchase_id → addonByMetadata returns not found.
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_addon_1"},
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(500), "currency": "usd"},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected error from Handle")
	}
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected *port.IgnoredEvent, got %T: %v", err, err)
	}
	if ig.Reason != "no_handler" {
		t.Fatalf("IgnoredEvent.Reason = %q, want %q", ig.Reason, "no_handler")
	}
}

// TestAddonInvoicePaid_AmountMismatch_Parked verifies that an open add-on
// purchase whose invoice amount does not match is parked (BIL-PAY-7).
func TestAddonInvoicePaid_AmountMismatch_Parked(t *testing.T) {
	openAddon := domain.QuotaAddonPurchase{
		PurchaseID:  "apur-1",
		TenantID:    tenantA,
		Status:      domain.PurchasePendingPayment,
		AmountMinor: 3000,
		Currency:    "USD",
		CreatedAt:   now.Add(-time.Minute),
	}
	s := buildService(func(s *Service) {
		s.Addons = &stubAddons{purchase: openAddon, found: true}
		s.Log = &capturingLog{}
	})
	h := AddonInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{ProviderCreatedAt: now}
	// Invoice paid for only 1500 minor.
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_addon_mismatch"},
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(1500), "currency": "usd"},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected ParkedEvent for add-on amount mismatch")
	}
	var parked *port.ParkedEvent
	if !errors.As(err, &parked) {
		t.Fatalf("expected *port.ParkedEvent, got %T: %v", err, err)
	}
	if parked.Reason != "invoice_amount_mismatch" {
		t.Fatalf("ParkedEvent.Reason = %q, want %q", parked.Reason, "invoice_amount_mismatch")
	}
}

// TestAddonInvoicePaid_AlreadySettled_Idempotent verifies that a confirmed
// add-on purchase is treated as already processed (ignored).
func TestAddonInvoicePaid_AlreadySettled_Idempotent(t *testing.T) {
	confirmedAddon := domain.QuotaAddonPurchase{
		PurchaseID:  "apur-done",
		TenantID:    tenantA,
		Status:      domain.PurchaseConfirmed, // not open
		AmountMinor: 1000,
		Currency:    "USD",
	}
	s := buildService(func(s *Service) {
		s.Addons = &stubAddons{purchase: confirmedAddon, found: true}
	})
	h := AddonInvoicePaid{S: s, Next: nil}
	ev := domain.PaymentEvent{ProviderCreatedAt: now}
	cur := domain.ProviderObjectState{
		Ref:    domain.ProviderObjectRef{Kind: domain.ObjectInvoice, ID: "in_done"},
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(1000), "currency": "usd"},
	}
	_, err := h.Handle(context.Background(), tenantA, ev, cur)
	if err == nil {
		t.Fatal("expected ignored error for already-settled add-on purchase")
	}
	var ig *port.IgnoredEvent
	if !errors.As(err, &ig) {
		t.Fatalf("expected *port.IgnoredEvent, got %T: %v", err, err)
	}
	if ig.Reason != "purchase_"+string(domain.PurchaseConfirmed) {
		t.Fatalf("IgnoredEvent.Reason = %q, want %q", ig.Reason, "purchase_"+string(domain.PurchaseConfirmed))
	}
}

// ── invoicePaysFor ────────────────────────────────────────────────────────────

// TestInvoicePaysFor_ExactAmountAndCurrency verifies the matching helper for
// an invoice paid for the exact amount and currency.
func TestInvoicePaysFor_ExactAmountAndCurrency(t *testing.T) {
	cur := domain.ProviderObjectState{
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(1000), "currency": "usd"},
	}
	want := domain.Money{AmountMinor: 1000, Currency: "USD"}
	if !invoicePaysFor(cur, want) {
		t.Error("invoicePaysFor should return true for matching amount and currency")
	}
}

// TestInvoicePaysFor_ZeroInvoiceNeverMatchesNonZeroPurchase verifies that a
// zero-amount paid invoice never satisfies a non-zero purchase (BIL-PAY-7
// defensive check).
func TestInvoicePaysFor_ZeroInvoiceNeverMatchesNonZeroPurchase(t *testing.T) {
	cur := domain.ProviderObjectState{
		Status: "paid",
		Fields: map[string]any{"amount_paid_minor": int64(0), "currency": "usd"},
	}
	want := domain.Money{AmountMinor: 1000, Currency: "USD"}
	if invoicePaysFor(cur, want) {
		t.Error("invoicePaysFor should return false when paid amount is 0 but purchase wants 1000")
	}
}

// TestInvoicePaysFor_NotPaid verifies that a non-paid invoice never matches.
func TestInvoicePaysFor_NotPaid(t *testing.T) {
	cur := domain.ProviderObjectState{
		Status: "open",
		Fields: map[string]any{"amount_paid_minor": int64(1000), "currency": "usd"},
	}
	want := domain.Money{AmountMinor: 1000, Currency: "USD"}
	if invoicePaysFor(cur, want) {
		t.Error("invoicePaysFor should return false for non-paid invoice")
	}
}

// TestCloseInvoice_ManualProvider covers line 64 of purchase_invoice.go: when
// the provider is "manual", closeInvoice returns an empty purchaseInvoice
// immediately without calling any provider.
func TestCloseInvoice_ManualProvider(t *testing.T) {
	s := buildService()
	target := invoiceTarget{TenantID: tenantA, PurchaseID: "p1"}
	result, err := s.closeInvoice(context.Background(), manualProvider, nil, target, "key:p1:void")
	if err != nil || result.ID != "" {
		t.Errorf("manual provider: expected empty result, got %+v %v", result, err)
	}
}
