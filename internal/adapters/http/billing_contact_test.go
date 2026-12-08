// Scenario tests for the two billing contact endpoints:
//
//	GET /api/v1/tenants/:id/billing-contact  (B-P25)
//	PUT /api/v1/tenants/:id/billing-contact  (B-P26)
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

type billingContactStub struct {
	app.Unimplemented
	getBillingContact    func() (app.BillingContact, error)
	updateBillingContact func() (app.BillingContact, error)
}

func (s *billingContactStub) GetBillingContact(ctx context.Context, c app.Caller, id string) (app.BillingContact, error) {
	if s.getBillingContact != nil {
		return s.getBillingContact()
	}
	return s.Unimplemented.GetBillingContact(ctx, c, id)
}

func (s *billingContactStub) UpdateBillingContact(ctx context.Context, c app.Caller, id string, r app.BillingContact) (app.BillingContact, error) {
	if s.updateBillingContact != nil {
		return s.updateBillingContact()
	}
	return s.Unimplemented.UpdateBillingContact(ctx, c, id, r)
}

func newBillingContactRouter(t *testing.T, s *billingContactStub) *Router {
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

func billingContactURL() string { return "/api/v1/tenants/" + tenantA + "/billing-contact" }

const validContactBody = `{"billing_contact_email":"billing@acme.example","country":"AE","tax_id":"100123-AB","record_version":4}`

// ═══════════════════════════════════════════════════════════════════════════════
// B-P25: GET /billing-contact
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during get billing contact.
func TestGetBillingContact_DBUnavailable(t *testing.T) {
	s := &billingContactStub{getBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"GET", billingContactURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member role lacks billing.view → 403.
func TestGetBillingContact_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", billingContactURL(), "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// tenant_admin has billing.view → allowed on GET.
func TestGetBillingContact_TenantAdminAllowed(t *testing.T) {
	s := &billingContactStub{getBillingContact: func() (app.BillingContact, error) {
		email := "billing@acme.example"
		return app.BillingContact{BillingContactEmail: &email, RecordVersion: 1}, nil
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"GET", billingContactURL(), "", identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code == http.StatusForbidden {
		t.Errorf("tenant_admin: must be allowed (has billing.view), got 403 %s", w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P26: PUT /billing-contact
// ═══════════════════════════════════════════════════════════════════════════════

// tenant_admin lacks payment_method.manage → 403 on PUT.
// (B-P26 requires payment_method.manage — owner only.)
func TestUpdateBillingContact_TenantAdminForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("tenant_admin: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// Stale record_version → 409 OPTIMISTIC_LOCK_CONFLICT.
func TestUpdateBillingContact_StaleRecordVersion(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrOptimisticLockConflict, "record_version mismatch")
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "OPTIMISTIC_LOCK_CONFLICT" {
		t.Errorf("stale rv: got %d %s, want 409 OPTIMISTIC_LOCK_CONFLICT", w.Code, errorCode(w))
	}
}

// Invalid country code (not ISO 3166-1 alpha-2) → 400 VALIDATION_ERROR.
func TestUpdateBillingContact_InvalidCountryCode(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"billing_contact_email":"billing@acme.example","country":"INVALID","tax_id":"100123-AB","record_version":1}`
	w := do(r, req{"PUT", billingContactURL(), body, ownerHeader()})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("invalid country: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// Missing record_version (required min=1) → 400 VALIDATION_ERROR.
func TestUpdateBillingContact_MissingRecordVersion(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"billing_contact_email":"billing@acme.example","country":"AE"}`
	w := do(r, req{"PUT", billingContactURL(), body, ownerHeader()})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("missing rv: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// Provider unavailable during UpdateCustomer call → 503.
func TestUpdateBillingContact_ProviderUnavailable(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during update.
func TestUpdateBillingContact_DBUnavailable(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ptr returns a pointer to v; used in table-driven tests that need *T fields.
func ptr[T any](v T) *T { p := v; return &p }

// ═══════════════════════════════════════════════════════════════════════════════
// B-P25 happy-path tests
// ═══════════════════════════════════════════════════════════════════════════════

// B-P25 happy path: contact exists → 200 with the contact payload.
func TestB_P25_GetContact_200(t *testing.T) {
	s := &billingContactStub{getBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{BillingContactEmail: ptr("billing@acme.example"), RecordVersion: 1}, nil
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"GET", billingContactURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("happy path GET: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// B-P25 null/empty contact: no contact set → 200 with zero-value contact.
func TestB_P25_Null_200(t *testing.T) {
	s := &billingContactStub{getBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, nil
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"GET", billingContactURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("null contact GET: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P26 happy-path test
// ═══════════════════════════════════════════════════════════════════════════════

// B-P26 happy path: valid body → 200 with updated contact.
func TestB_P26_Update_200(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{BillingContactEmail: ptr("billing@acme.example"), RecordVersion: 5}, nil
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("happy path PUT: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Renamed variants required by Excel test sheet
// ═══════════════════════════════════════════════════════════════════════════════

// Missing record_version (required min=1) → 400 VALIDATION_ERROR.
func TestUpdateBillingContact_MissingRecord_version_400(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"billing_contact_email":"billing@acme.example","country":"AE"}`
	w := do(r, req{"PUT", billingContactURL(), body, ownerHeader()})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("missing rv: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// Provider unavailable during UpdateCustomer call → 503.
func TestUpdateBillingContact_ProviderUnavailable_503(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during update → 503.
func TestUpdateBillingContact_DbUnavailable_503(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
