// Scenario tests for the four payments & invoices endpoints:
//
//	GET  /api/v1/tenants/:id/payment-methods                (B-P15)
//	POST /api/v1/tenants/:id/payment-methods/setup-session  (B-P16)
//	GET  /api/v1/tenants/:id/invoices                       (B-P17)
//	GET  /api/v1/tenants/:id/invoices/:invoice_id/download  (B-P18)
package http

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── stub and router helpers ───────────────────────────────────────────────────

type paymentsStub struct {
	app.Unimplemented
	listPaymentMethods func() (app.PaymentMethodList, error)
	createSetupSession func() (app.HostedSession, error)
	listInvoices       func() (app.List[app.InvoiceView], error)
	invoiceDownloadURL func() (string, error)
}

func (s *paymentsStub) ListPaymentMethods(ctx context.Context, c app.Caller, id string) (app.PaymentMethodList, error) {
	if s.listPaymentMethods != nil {
		return s.listPaymentMethods()
	}
	return s.Unimplemented.ListPaymentMethods(ctx, c, id)
}
func (s *paymentsStub) CreateSetupSession(ctx context.Context, c app.Caller, id string) (app.HostedSession, error) {
	if s.createSetupSession != nil {
		return s.createSetupSession()
	}
	return s.Unimplemented.CreateSetupSession(ctx, c, id)
}
func (s *paymentsStub) ListInvoices(ctx context.Context, c app.Caller, id string, f app.InvoiceFilter) (app.List[app.InvoiceView], error) {
	if s.listInvoices != nil {
		return s.listInvoices()
	}
	return s.Unimplemented.ListInvoices(ctx, c, id, f)
}
func (s *paymentsStub) InvoiceDownloadURL(ctx context.Context, c app.Caller, tenantID, invoiceID string) (string, error) {
	if s.invoiceDownloadURL != nil {
		return s.invoiceDownloadURL()
	}
	return s.Unimplemented.InvoiceDownloadURL(ctx, c, tenantID, invoiceID)
}

func newPaymentsRouter(t *testing.T, s *paymentsStub) *Router {
	t.Helper()
	api := &APIConfig{
		GinConfig:          testGin(),
		Tenant:             s,
		Internal:           s,
		Operator:           s,
		Idem:               &Idempotency{Repo: newMemIdem(), Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
	}
	return NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})
}

func paymentMethodsURL() string { return "/api/v1/tenants/" + tenantA + "/payment-methods" }
func setupSessionURL() string   { return paymentMethodsURL() + "/setup-session" }
func invoicesURL() string       { return "/api/v1/tenants/" + tenantA + "/invoices" }
func invoiceDownloadURL2() string {
	return "/api/v1/tenants/" + tenantA + "/invoices/" + someID + "/download"
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P15: GET /payment-methods
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during payment method list.
func TestListPaymentMethods_DBUnavailable(t *testing.T) {
	s := &paymentsStub{listPaymentMethods: func() (app.PaymentMethodList, error) {
		return app.PaymentMethodList{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", paymentMethodsURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member role lacks payment_method.manage — can_manage=false but still gets 200.
// (B-P15 requires billing.view, not payment_method.manage, so member is blocked.)
func TestListPaymentMethods_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", paymentMethodsURL(), "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// tenant_admin has billing.view → allowed, but can_manage=false (lacks payment_method.manage).
func TestListPaymentMethods_TenantAdminCannotManage(t *testing.T) {
	s := &paymentsStub{listPaymentMethods: func() (app.PaymentMethodList, error) {
		return app.PaymentMethodList{Items: []app.PaymentMethodView{}, CanManage: false}, nil
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", paymentMethodsURL(), "", identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code == http.StatusForbidden {
		t.Errorf("tenant_admin: must be allowed (has billing.view), got 403 %s", w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P16: POST /payment-methods/setup-session
// ═══════════════════════════════════════════════════════════════════════════════

// Provider unavailable during setup session creation.
func TestCreateSetupSession_ProviderUnavailable(t *testing.T) {
	s := &paymentsStub{createSetupSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"POST", setupSessionURL(), "{}", ownerHeaderWithKey("setup-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during setup session.
func TestCreateSetupSession_DBUnavailable(t *testing.T) {
	s := &paymentsStub{createSetupSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"POST", setupSessionURL(), "{}", ownerHeaderWithKey("setup-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// non-owner lacks payment_method.manage → 403.
func TestCreateSetupSession_TenantAdminForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"POST", setupSessionURL(), "{}", identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code != http.StatusForbidden {
		t.Errorf("tenant_admin: got %d, want 403", w.Code)
	}
}

// Idempotency replay on setup session.
func TestCreateSetupSession_IdempotentReplay(t *testing.T) {
	exp := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &paymentsStub{createSetupSession: func() (app.HostedSession, error) {
		return app.HostedSession{URL: "https://checkout.stripe.com/setup/cs_1", ExpiresAt: exp}, nil
	}}
	r := newPaymentsRouter(t, s)
	h := ownerHeaderWithKey("setup-replay-001")
	first := do(r, req{"POST", setupSessionURL(), "{}", h})
	second := do(r, req{"POST", setupSessionURL(), "{}", h})
	// 201 → 200 on replay (§5.5)
	if first.Code != http.StatusCreated || second.Code != http.StatusOK ||
		second.Header().Get(headerReplayed) != "true" {
		t.Errorf("replay: first=%d second=%d replayed=%q, want 201/200/true",
			first.Code, second.Code, second.Header().Get(headerReplayed))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P17: GET /invoices
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during invoice list.
func TestListInvoices_DBUnavailable(t *testing.T) {
	s := &paymentsStub{listInvoices: func() (app.List[app.InvoiceView], error) {
		return app.List[app.InvoiceView]{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", invoicesURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member lacks billing.view → 403.
func TestListInvoices_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", invoicesURL(), "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// draft status hidden from tenant (returns empty list, not 403).
func TestListInvoices_DraftHiddenFromTenant(t *testing.T) {
	s := &paymentsStub{listInvoices: func() (app.List[app.InvoiceView], error) {
		return app.List[app.InvoiceView]{Items: []app.InvoiceView{}}, nil
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", invoicesURL() + "?status=draft", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("draft filter: got %d, want 200 (empty list)", w.Code)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P18: GET /invoices/:invoice_id/download
// ═══════════════════════════════════════════════════════════════════════════════

// Draft invoice cannot be downloaded → 409 INVOICE_NOT_FINALISED.
func TestInvoiceDownload_DraftInvoice(t *testing.T) {
	s := &paymentsStub{invoiceDownloadURL: func() (string, error) {
		return "", domain.NewError(domain.ErrInvoiceNotFinalised, "invoice is a draft")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", invoiceDownloadURL2(), "", ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "INVOICE_NOT_FINALISED" {
		t.Errorf("draft: got %d %s, want 409 INVOICE_NOT_FINALISED", w.Code, errorCode(w))
	}
}

// Provider unavailable — cannot generate PDF URL.
func TestInvoiceDownload_ProviderUnavailable(t *testing.T) {
	s := &paymentsStub{invoiceDownloadURL: func() (string, error) {
		return "", domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", invoiceDownloadURL2(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during invoice download.
func TestInvoiceDownload_DBUnavailable(t *testing.T) {
	s := &paymentsStub{invoiceDownloadURL: func() (string, error) {
		return "", domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", invoiceDownloadURL2(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member lacks billing.download_invoice → 403.
func TestInvoiceDownload_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", invoiceDownloadURL2(), "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}
