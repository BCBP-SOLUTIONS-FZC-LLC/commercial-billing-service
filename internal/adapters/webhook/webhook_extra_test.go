// Additional scenario tests for B-W1 POST /api/v1/webhooks/:provider
package webhook

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// dbDownLedger simulates DB failure on ledger INSERT.
// Embeds fakeLedger to satisfy the full LedgerRepo interface.
type dbDownLedger struct{ fakeLedger }

func (*dbDownLedger) Insert(_ context.Context, _ domain.LedgerEntry) (bool, error) {
	return false, errors.New("connection refused")
}

// kindProvider verifies successfully and returns a specific normalised event kind.
type kindProvider struct {
	fakeProvider
	kind    domain.NormalisedKind
	objKind domain.ProviderObjectKind
}

func (k kindProvider) VerifyAndNormalise(_ context.Context, _ http.Header, _ []byte) (domain.PaymentEvent, error) {
	return domain.PaymentEvent{
		Provider: "stripe", ProviderEventID: "evt_kind_1", EventType: string(k.kind),
		Kind: k.kind, CustomerRef: "cus_1",
		Object:            domain.ProviderObjectRef{Kind: k.objKind, ID: "sub_1"},
		ProviderCreatedAt: time.Now(), Payload: []byte(`{}`),
	}, nil
}
func (k kindProvider) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{WebhookRedelivery: true}
}

func serveKind(providers map[string]port.PaymentProvider, l port.LedgerRepo, path, body string) *httptest.ResponseRecorder {
	h := &Handler{
		Providers:          providerLookup(providers),
		Ledger:             l,
		Customers:          customers{"cus_1": "t1"},
		MaxBodyBytes:       256 * 1024,
		OnSignatureFailure: func(string) {},
	}
	r := gin.New()
	h.Register(r)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Stripe-Signature", "t=1,v1=abc")
	r.ServeHTTP(w, req)
	return w
}

type providerLookup map[string]port.PaymentProvider

func (l providerLookup) Loaded(n string) (port.PaymentProvider, bool) { p, ok := l[n]; return p, ok }

// DB unavailable during ledger INSERT → 503 (provider will retry).
// LLD: "DB down → 503 (provider retries for up to 3 days)"
func TestWebhook_DBUnavailable(t *testing.T) {
	w := serveKind(
		map[string]port.PaymentProvider{"stripe": fakeProvider{webhooks: true, verifyOK: true}},
		&dbDownLedger{},
		"/api/v1/webhooks/stripe", `{"id":"evt_db_down"}`,
	)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("DB down: got %d, want 503", w.Code)
	}
}

// Body > 256 KiB → 413 PAYLOAD_TOO_LARGE. LLD: "Raw bytes ≤ 256 KiB (413 otherwise)"
func TestWebhook_OversizeBody(t *testing.T) {
	h := &Handler{
		Providers:          lookup{"stripe": fakeProvider{webhooks: true, verifyOK: true}},
		Ledger:             &fakeLedger{},
		Customers:          customers{},
		MaxBodyBytes:       256 * 1024,
		OnSignatureFailure: func(string) {},
	}
	r := gin.New()
	h.Register(r)
	w := httptest.NewRecorder()
	bigBody := strings.Repeat("x", 256*1024+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", strings.NewReader(bigBody))
	req.Header.Set("Stripe-Signature", "t=1,v1=abc")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize: got %d, want 413", w.Code)
	}
}

// customer.subscription.deleted → 200 stored (subscription ended event).
func TestWebhook_SubscriptionDeleted(t *testing.T) {
	l := &fakeLedger{}
	w := serveKind(
		map[string]port.PaymentProvider{"stripe": kindProvider{
			fakeProvider: fakeProvider{webhooks: true, verifyOK: true},
			kind:         domain.KindSubscriptionEnded,
			objKind:      domain.ObjectSubscription,
		}},
		l,
		"/api/v1/webhooks/stripe", `{"id":"evt_sub_deleted"}`,
	)
	if w.Code != http.StatusOK {
		t.Errorf("sub deleted: got %d, want 200", w.Code)
	}
	if len(l.inserted) != 1 || l.inserted[0].NormalisedKind != string(domain.KindSubscriptionEnded) {
		t.Errorf("sub deleted: not stored correctly, inserted=%+v", l.inserted)
	}
}

// Unrecognised event type → 200 stored with kind=ignored, no processing.
func TestWebhook_UnrecognisedEventIgnored(t *testing.T) {
	l := &fakeLedger{}
	w := serveKind(
		map[string]port.PaymentProvider{"stripe": kindProvider{
			fakeProvider: fakeProvider{webhooks: true, verifyOK: true},
			kind:         domain.KindIgnored,
			objKind:      domain.ObjectCustomer,
		}},
		l,
		"/api/v1/webhooks/stripe", `{"id":"evt_unknown_type"}`,
	)
	if w.Code != http.StatusOK {
		t.Errorf("ignored: got %d, want 200", w.Code)
	}
}
