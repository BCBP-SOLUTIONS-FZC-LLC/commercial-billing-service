package stripe

import (
	"context"
	"errors"
	"testing"
	"time"

	stripego "github.com/stripe/stripe-go/v87"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
)

// UpdateCustomer, ReleaseSchedule, SetCancelAtPeriodEnd, CancelNow,
// VoidInvoice and FinalizeInvoice are thin wrappers around a single Stripe
// call. We test the happy path and the error mapping (§18.8).

func TestUpdateCustomerSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/customers/cus_1", 200, map[string]any{"id": "cus_1", "object": "customer"})
	if err := a.UpdateCustomer(context.Background(), cus, port.CustomerInput{Name: "Acme", Email: "a@b.com"}, "idem-uc"); err != nil {
		t.Fatal(err)
	}
	r := f.only("POST", "/v1/customers/cus_1")
	wantForm(t, r, "name", "Acme", "email", "a@b.com")
	if r.Idem != "idem-uc" {
		t.Errorf("idempotency key %q", r.Idem)
	}
}

func TestUpdateCustomerError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/customers/cus_1", 503, unavailable)
	if err := a.UpdateCustomer(context.Background(), cus, port.CustomerInput{}, "k"); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}

func TestReleaseScheduleSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1/release", 200,
		map[string]any{"id": "sub_sched_1", "object": "subscription_schedule"})
	if err := a.ReleaseSchedule(context.Background(), port.ScheduleRef{ProviderScheduleID: "sub_sched_1"}, "idem-rs"); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseScheduleError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1/release", 503, unavailable)
	if err := a.ReleaseSchedule(context.Background(), port.ScheduleRef{ProviderScheduleID: "sub_sched_1"}, "k"); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}

func TestSetCancelAtPeriodEndSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/subscriptions/sub_1", 200, sub("sub_1", "active", nil))
	if err := a.SetCancelAtPeriodEnd(context.Background(), subRef, true, "idem-sc"); err != nil {
		t.Fatal(err)
	}
	wantForm(t, f.only("POST", "/v1/subscriptions/sub_1"), "cancel_at_period_end", "true")
}

func TestSetCancelAtPeriodEndError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/subscriptions/sub_1", 503, unavailable)
	if err := a.SetCancelAtPeriodEnd(context.Background(), subRef, false, "k"); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}

func TestCancelNowSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("DELETE", "/v1/subscriptions/sub_1", 200, sub("sub_1", "canceled", nil))
	if err := a.CancelNow(context.Background(), subRef, "idem-cn"); err != nil {
		t.Fatal(err)
	}
	r := f.only("DELETE", "/v1/subscriptions/sub_1")
	wantForm(t, r, "prorate", "false", "invoice_now", "false")
}

func TestCancelNowError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("DELETE", "/v1/subscriptions/sub_1", 503, unavailable)
	if err := a.CancelNow(context.Background(), subRef, "k"); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}

func TestVoidInvoiceSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/invoices/in_1/void", 200, invoice("in_1", "void", nil))
	if err := a.VoidInvoice(context.Background(), invRef, "idem-vi"); err != nil {
		t.Fatal(err)
	}
}

func TestVoidInvoiceError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/invoices/in_1/void", 503, unavailable)
	if err := a.VoidInvoice(context.Background(), invRef, "k"); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}

func TestFinalizeInvoiceSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/invoices/in_1/finalize", 200, invoice("in_1", "open", nil))
	if err := a.FinalizeInvoice(context.Background(), invRef, "idem-fi"); err != nil {
		t.Fatal(err)
	}
	wantForm(t, f.only("POST", "/v1/invoices/in_1/finalize"), "auto_advance", "true")
}

func TestFinalizeInvoiceError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("POST", "/v1/invoices/in_1/finalize", 503, unavailable)
	if err := a.FinalizeInvoice(context.Background(), invRef, "k"); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}

// newLimiter returns nil when rps <= 0 (no rate limiting in test mode) and
// a non-nil limiter for positive values.
func TestNewLimiterZeroRPS(t *testing.T) {
	if newLimiter(0, time.Now) != nil {
		t.Error("newLimiter(0) must return nil")
	}
	if newLimiter(-1, time.Now) != nil {
		t.Error("newLimiter(-1) must return nil")
	}
	if l := newLimiter(5, time.Now); l == nil || l.rate != 5 {
		t.Error("newLimiter(5) must return a non-nil limiter with rate 5")
	}
}

// linePrice returns "" when the pricing field is absent.
func TestLinePriceNilPricing(t *testing.T) {
	line := &stripego.InvoiceLineItem{Pricing: nil}
	if got := linePrice(line); got != "" {
		t.Errorf("nil Pricing: got %q, want empty", got)
	}
	line2 := &stripego.InvoiceLineItem{Pricing: &stripego.InvoiceLineItemPricing{PriceDetails: nil}}
	if got := linePrice(line2); got != "" {
		t.Errorf("nil PriceDetails: got %q, want empty", got)
	}
}

// DeleteDraftInvoice treats a not-found as success (already gone).
func TestDeleteDraftInvoiceNotFound(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("DELETE", "/v1/invoices/in_1", 404, apiErr("invalid_request_error", "resource_missing"))
	if err := a.DeleteDraftInvoice(context.Background(), invRef); err != nil {
		t.Fatalf("not-found should be treated as success: %v", err)
	}
}

func TestDeleteDraftInvoiceSuccess(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("DELETE", "/v1/invoices/in_1", 200, map[string]any{"id": "in_1", "object": "invoice", "deleted": true})
	if err := a.DeleteDraftInvoice(context.Background(), invRef); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteDraftInvoiceError(t *testing.T) {
	f, a := newFakeStripe(t)
	f.on("DELETE", "/v1/invoices/in_1", 503, unavailable)
	if err := a.DeleteDraftInvoice(context.Background(), invRef); !errors.Is(err, port.ErrProviderUnavailable) {
		t.Fatalf("got %v, want ErrProviderUnavailable", err)
	}
}
