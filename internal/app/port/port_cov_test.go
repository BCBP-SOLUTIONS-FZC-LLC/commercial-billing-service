package port

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// F-3 (rev 0.71): a missing provider object is not a price mismatch; it
// means Billing and the provider disagree (500 INTERNAL, paged).
func TestProviderErrorToDomainPriceAndNotFound(t *testing.T) {
	for in, want := range map[error]domain.ErrorCode{
		fmt.Errorf("price: %w", ErrPriceMismatch): domain.ErrProviderPriceMismatch,
		fmt.Errorf("gone: %w", ErrNotFound):       domain.ErrInternal,
	} {
		var de *domain.DomainError
		if !errors.As(ProviderErrorToDomain(in), &de) || de.Code != want {
			t.Errorf("%v → %+v, want %s", in, de, want)
		}
	}
}

func TestErrorStringsAndCurrency(t *testing.T) {
	if got := (&IgnoredEvent{Reason: "stale"}).Error(); got != "ignored: stale" {
		t.Errorf("IgnoredEvent = %q", got)
	}
	if got := (ErrDeclined{Code: "card_declined"}).Error(); got != "payment declined: card_declined" {
		t.Errorf("ErrDeclined = %q", got)
	}
	c := ProviderCapabilities{Currencies: []string{"USD", "EUR"}}
	if !c.SupportsCurrency("EUR") || c.SupportsCurrency("GBP") {
		t.Error("SupportsCurrency wrong")
	}
}

// SeatUsage.InUse returns active users plus pending invitations (BIL-SEAT-3).
func TestSeatUsageInUse(t *testing.T) {
	u := SeatUsage{ActiveUsers: 3, PendingInvitations: 2}
	if got := u.InUse(); got != 5 {
		t.Errorf("InUse() = %d, want 5", got)
	}
	if got := (SeatUsage{}).InUse(); got != 0 {
		t.Errorf("zero InUse() = %d, want 0", got)
	}
}

// NopTracer is the zero-value tracer used in tests and before the server
// installs one; every method must be safe to call without panicking.
func TestNopTracerDoesNotPanic(t *testing.T) {
	bg := context.Background()
	var tr Tracer = NopTracer{}

	ctx1, end1 := tr.Start(bg, "span1", Attr{Key: "k", Value: "v"})
	if ctx1 == nil {
		t.Error("Start returned nil context")
	}
	end1(nil) // must not panic

	ctx2, end2 := tr.StartLinked(bg, "span2", TraceLink{TraceID: "abc", MessageID: "m1"})
	if ctx2 == nil {
		t.Error("StartLinked returned nil context")
	}
	end2(fmt.Errorf("test error")) // must not panic even with an error

	fields := tr.LogFields(bg)
	if fields != nil {
		t.Errorf("LogFields outside span = %v, want nil", fields)
	}
}

// ParkedEvent.Error covers the second Error() method in payment_provider.go
// (a callback Billing must not apply, §8.15 step 4).
func TestParkedEventError(t *testing.T) {
	e := &ParkedEvent{Reason: "superseded"}
	if got := e.Error(); got != "parked: superseded" {
		t.Errorf("ParkedEvent.Error() = %q", got)
	}
}

// ProviderNotEnabled returns a domain error for BIL-PROV-1.
func TestProviderNotEnabledError(t *testing.T) {
	err := ProviderNotEnabled("stripe", "not certified")
	if err == nil {
		t.Fatal("ProviderNotEnabled returned nil")
	}
	if got := err.Error(); got == "" {
		t.Error("ProviderNotEnabled error string is empty")
	}
}

// NopMetrics accepts every call without effect (a Service built without metrics).
func TestNopMetricsAcceptsEveryCall(t *testing.T) {
	var m Metrics = NopMetrics{}
	m.PurchaseToEvent("seats", time.Second)
	m.SagaConfirmed("ok", time.Second)
	m.RPConvertAttempt("ok")
	m.UnmatchedConversion()
	m.DowngradeBlocked("seats")
	m.RepricingScheduled("pro")
	m.SeatChange("purchase", "ok")
	m.SeatProjectionMismatch()
	m.ProrationDeferred("seats", "USD", 1)
	m.AddonPurchase("tokens_1m", "ok")
	m.PaymentFailure("card_declined")
	m.DunningTransition("past_due")
	m.InvoiceDisposition("paid")
	m.WebhookProcessed("stripe", "invoice_paid", "ok", time.Second)
	m.SagasOverdue(0)
	m.ReconciliationFindings(nil)
	m.CrossTenantJobRun("recon", "ok")
}
