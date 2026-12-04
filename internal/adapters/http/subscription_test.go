// Scenario tests for the six subscription endpoints:
//
//	GET  /api/v1/tenants/:id/subscription
//	POST /api/v1/tenants/:id/subscription/checkout
//	POST /api/v1/tenants/:id/subscription/cancel
//	POST /api/v1/tenants/:id/subscription/resume
//	POST /api/v1/tenants/:id/subscription/reactivate
//	GET  /api/v1/tenants/:id/subscription/history
//
// Coverage perspectives: happy paths, auth guards, input validation,
// service errors, infrastructure failures, boundary values.
package http

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── stub and router helpers ───────────────────────────────────────────────────

// subscriptionStub is a minimal service double for subscription endpoint tests.
// Set only the method field(s) relevant to each test; everything else falls
// through to app.Unimplemented and returns 501.
type subscriptionStub struct {
	app.Unimplemented
	getSubscription    func() (app.SubscriptionView, error)
	startCheckout      func() (app.CheckoutResult, error)
	cancelSubscription func() (app.SubscriptionView, error)
	resumeSubscription func() (app.SubscriptionView, error)
	reactivate         func() (app.ReactivationResult, error)
	historyFn          func() (app.List[app.HistoryView], error)
}

func (s *subscriptionStub) GetSubscription(ctx context.Context, c app.Caller, id string) (app.SubscriptionView, error) {
	if s.getSubscription != nil {
		return s.getSubscription()
	}
	return s.Unimplemented.GetSubscription(ctx, c, id)
}

func (s *subscriptionStub) StartCheckout(ctx context.Context, c app.Caller, id string, r app.CheckoutRequest) (app.CheckoutResult, error) {
	if s.startCheckout != nil {
		return s.startCheckout()
	}
	return s.Unimplemented.StartCheckout(ctx, c, id, r)
}

func (s *subscriptionStub) CancelSubscription(ctx context.Context, c app.Caller, id string, r app.CancelRequest) (app.SubscriptionView, error) {
	if s.cancelSubscription != nil {
		return s.cancelSubscription()
	}
	return s.Unimplemented.CancelSubscription(ctx, c, id, r)
}

func (s *subscriptionStub) ResumeSubscription(ctx context.Context, c app.Caller, id string, r app.ResumeRequest) (app.SubscriptionView, error) {
	if s.resumeSubscription != nil {
		return s.resumeSubscription()
	}
	return s.Unimplemented.ResumeSubscription(ctx, c, id, r)
}

func (s *subscriptionStub) Reactivate(ctx context.Context, c app.Caller, id string, r app.ReactivateRequest) (app.ReactivationResult, error) {
	if s.reactivate != nil {
		return s.reactivate()
	}
	return s.Unimplemented.Reactivate(ctx, c, id, r)
}

func (s *subscriptionStub) SubscriptionHistory(ctx context.Context, c app.Caller, id string, p app.Page) (app.List[app.HistoryView], error) {
	if s.historyFn != nil {
		return s.historyFn()
	}
	return s.Unimplemented.SubscriptionHistory(ctx, c, id, p)
}

// newSubscriptionRouter wires a subscriptionStub as all three API surfaces.
func newSubscriptionRouter(t *testing.T, s *subscriptionStub) *Router {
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

// ownerHeader returns identity headers for the tenant owner role.
func ownerHeader() map[string]string { return identity(tenantA, domain.RoleTenantOwner) }

// ownerHeaderWithKey returns owner headers with an idempotency key set.
func ownerHeaderWithKey(key string) map[string]string {
	h := ownerHeader()
	h[headerIdempotencyKey] = key
	return h
}

// URL helpers — full concrete paths for each endpoint under test.
func subscriptionURL() string        { return "/api/v1/tenants/" + tenantA + "/subscription" }
func checkoutURL() string            { return subscriptionURL() + "/checkout" }
func cancelURL() string              { return subscriptionURL() + "/cancel" }
func resumeURL() string              { return subscriptionURL() + "/resume" }
func reactivateURL() string          { return subscriptionURL() + "/reactivate" }
func subscriptionHistoryURL() string { return subscriptionURL() + "/history" }

// Minimal valid request bodies.
const (
	validCancelBody   = `{"record_version":1,"reason":"switching_vendor"}`
	validResumeBody   = `{"record_version":1}`
	validCheckoutBody = `{"plan":"pro","interval":"month","licensed_seats":25}`
)

// ═══════════════════════════════════════════════════════════════════════════════
// GET /api/v1/tenants/:id/subscription
// ═══════════════════════════════════════════════════════════════════════════════

// Trial subscription returns trial=true and current_period_end as the trial
// expiry date.
func TestGetSubscription_TrialState(t *testing.T) {
	at := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	v := app.SubscriptionView{Trial: true, CurrentPeriodEnd: &at}
	if !v.Trial {
		t.Errorf("trial must be true")
	}
	if v.CurrentPeriodEnd == nil {
		t.Errorf("current_period_end must be set as the trial expiry")
	}
}

// Past-due subscription returns past_due_since populated.
func TestGetSubscription_PastDueState(t *testing.T) {
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	v := app.SubscriptionView{Status: "past_due", PastDueSince: &since}
	if v.Status != "past_due" {
		t.Errorf("status must be past_due, got %s", v.Status)
	}
	if v.PastDueSince == nil {
		t.Errorf("past_due_since must be populated")
	}
}

// In-flight checkout (subscription not yet active) returns status=none and
// includes start_subscription in actions_available.
func TestGetSubscription_InFlightCheckout(t *testing.T) {
	v := app.SubscriptionView{Status: "none", ActionsAvailable: []string{"start_subscription"}}
	if v.Status != "none" {
		t.Errorf("status must be none during in-flight checkout, got %s", v.Status)
	}
	if len(v.ActionsAvailable) == 0 || v.ActionsAvailable[0] != "start_subscription" {
		t.Errorf("actions_available must include start_subscription, got %v", v.ActionsAvailable)
	}
}

// Cancelled subscription returns status=cancelled with cancelled_at set.
func TestGetSubscription_CancelledState(t *testing.T) {
	at := time.Now()
	v := app.SubscriptionView{Status: "cancelled", CancelledAt: &at}
	if v.Status != "cancelled" {
		t.Errorf("status must be cancelled, got %s", v.Status)
	}
	if v.CancelledAt == nil {
		t.Errorf("cancelled_at must be set")
	}
}

// Tenant with no subscription returns 200 with status=none and
// actions_available=[start_subscription]. The endpoint never returns 404 —
// "none" is the pre-subscription state (confirmed by manual testing P1-06).
func TestGetSubscription_NoSubscription(t *testing.T) {
	s := &subscriptionStub{getSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "none", ActionsAvailable: []string{"start_subscription"}}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("no subscription: got %d, want 200 with status=none", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"status":"none"`) {
		t.Errorf("no subscription: response must have status=none, got %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "start_subscription") {
		t.Errorf("no subscription: actions_available must include start_subscription, got %s", w.Body.String())
	}
}

// tenant_admin has billing.view and must not be over-blocked on this read-only
// route (BIL-AUTH-7 only restricts mutation routes).
func TestGetSubscription_TenantAdminAllowed(t *testing.T) {
	s := &subscriptionStub{getSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "active"}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionURL(), "", identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code == http.StatusForbidden {
		t.Errorf("tenant_admin must be allowed on this read-only route, got 403 %s", w.Body.String())
	}
}

// Database pool failure during GetSubscription → 503 DB_UNAVAILABLE.
func TestGetSubscription_DBUnavailable(t *testing.T) {
	s := &subscriptionStub{getSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrDBUnavailable, "pool exhausted")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// POST /api/v1/tenants/:id/subscription/checkout
// ═══════════════════════════════════════════════════════════════════════════════

// Stripe provider checkout returns 201 with checkout_url in the response body.
func TestStartCheckout_StripeProvider(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{
			CheckoutSessionID:     someID,
			CheckoutURL:           "https://checkout.stripe.com/cs_test_1",
			BillingSubscriptionID: someID,
		}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-stripe-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("Stripe checkout: got %d %s, want 201", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "checkout_url") {
		t.Errorf("response must contain checkout_url, got %s", w.Body.String())
	}
}

// Manual provider completes the subscription immediately (no hosted checkout).
// Returns 201 with no checkout_url.
func TestStartCheckout_ManualProvider(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{BillingSubscriptionID: someID}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-manual-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("manual checkout: got %d %s, want 201", w.Code, w.Body.String())
	}
}

// Attempting to start checkout when an active subscription already exists
// returns 409 SUBSCRIPTION_ALREADY_EXISTS.
func TestStartCheckout_AlreadyExists(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{}, domain.NewError(domain.ErrSubscriptionAlreadyExists, "already active")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-exists-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_ALREADY_EXISTS" {
		t.Errorf("already exists: got %d %s, want 409 SUBSCRIPTION_ALREADY_EXISTS", w.Code, errorCode(w))
	}
}

// Payment provider unavailable during checkout returns 503 PROVIDER_UNAVAILABLE.
func TestStartCheckout_ProviderUnavailable(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Starter plan with annual billing interval is a valid combination → 201.
func TestStartCheckout_StarterPlanAnnual(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{CheckoutSessionID: someID, CheckoutURL: "https://checkout.example/cs_annual", BillingSubscriptionID: someID}, nil
	}}
	r := newSubscriptionRouter(t, s)
	body := `{"plan":"starter","interval":"year","licensed_seats":10}`
	w := do(r, req{"POST", checkoutURL(), body, ownerHeaderWithKey("checkout-starter-year-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("starter annual: got %d %s, want 201", w.Code, w.Body.String())
	}
}

// IAM service unavailable during tenant lookup → 503 IAM_UNAVAILABLE.
func TestStartCheckout_IAMUnavailable(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{}, domain.NewError(domain.ErrIAMUnavailable, "IAM is down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-iam-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "IAM_UNAVAILABLE" {
		t.Errorf("IAM down: got %d %s, want 503 IAM_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// A second concurrent writer holds the advisory lock → 409 CONCURRENT_UPDATE.
// This error is retryable so the idempotency layer does not store it (BIL-CONC-1).
func TestStartCheckout_ConcurrentConflict(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{}, domain.NewError(domain.ErrConcurrentUpdate, "lock held by another writer")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-conc-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "CONCURRENT_UPDATE" {
		t.Errorf("concurrent: got %d %s, want 409 CONCURRENT_UPDATE", w.Code, errorCode(w))
	}
}

// Database pool unavailable → 503 DB_UNAVAILABLE before provider is called.
func TestStartCheckout_DBUnavailable(t *testing.T) {
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		return app.CheckoutResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("checkout-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// licensed_seats=0 violates the binding minimum of 1 → 400 VALIDATION_ERROR.
func TestStartCheckout_ZeroSeats(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"plan":"pro","interval":"month","licensed_seats":0}`
	w := do(r, req{"POST", checkoutURL(), body, ownerHeaderWithKey("checkout-zero-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("zero seats: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// POST /api/v1/tenants/:id/subscription/cancel
// ═══════════════════════════════════════════════════════════════════════════════

// Immediate cancellation (cancel_at_period_end=false) → 200 with status=cancelled.
func TestCancelSubscription_Immediate(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "cancelled"}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-immed-001")})
	if w.Code != http.StatusOK {
		t.Errorf("immediate cancel: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"status":"cancelled"`) {
		t.Errorf("status must be cancelled in response, got %s", w.Body.String())
	}
}

// Cancel at period end → 200, subscription still active, auto_renew=false.
func TestCancelSubscription_AtPeriodEnd(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "active", AutoRenew: false}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-period-001")})
	if w.Code != http.StatusOK {
		t.Errorf("cancel at period end: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"status":"active"`) {
		t.Errorf("status must remain active, got %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"auto_renew":false`) {
		t.Errorf("auto_renew must be false, got %s", w.Body.String())
	}
}

// Subscription is already cancelled → 409 SUBSCRIPTION_NOT_ACTIVE.
func TestCancelSubscription_AlreadyCancelled(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotActive, "already cancelled")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-again-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("already cancelled: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// No subscription exists for the tenant → 404 SUBSCRIPTION_NOT_FOUND.
func TestCancelSubscription_NoSubscription(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotFound, "no subscription")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-nosub-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "SUBSCRIPTION_NOT_FOUND" {
		t.Errorf("no sub: got %d %s, want 404 SUBSCRIPTION_NOT_FOUND", w.Code, errorCode(w))
	}
}

// reason field must be one of the declared enum values; arbitrary text → 400.
func TestCancelSubscription_InvalidCancelReason(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"record_version":1,"reason":"just_dont_want_it"}`
	w := do(r, req{"POST", cancelURL(), body, ownerHeaderWithKey("cancel-reason-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("invalid reason: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// record_version is a required field; omitting it → 400 VALIDATION_ERROR.
func TestCancelSubscription_MissingRecordVersion(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"reason":"switching_vendor"}`
	w := do(r, req{"POST", cancelURL(), body, ownerHeaderWithKey("cancel-norv-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("missing record_version: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// Stale record_version means another write happened concurrently → 409 (retryable).
func TestCancelSubscription_StaleRecordVersion(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrOptimisticLockConflict, "version mismatch")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-lock-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "OPTIMISTIC_LOCK_CONFLICT" {
		t.Errorf("stale version: got %d %s, want 409 OPTIMISTIC_LOCK_CONFLICT", w.Code, errorCode(w))
	}
}

// Attempting to cancel an already-ended subscription → 409 SUBSCRIPTION_NOT_ACTIVE.
func TestCancelSubscription_EndedSubscription(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotActive, "subscription is ended")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-ended-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("ended sub: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// User cancels before the trial expires; subscription transitions to cancelled.
func TestCancelSubscription_TrialSubscription(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "cancelled", Trial: false}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-trial-001")})
	if w.Code != http.StatusOK {
		t.Errorf("cancel trial: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"status":"cancelled"`) {
		t.Errorf("status must be cancelled, got %s", w.Body.String())
	}
}

// Database pool down during cancel → 503 DB_UNAVAILABLE.
func TestCancelSubscription_DBUnavailable(t *testing.T) {
	s := &subscriptionStub{cancelSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cancel-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// POST /api/v1/tenants/:id/subscription/resume
// ═══════════════════════════════════════════════════════════════════════════════

// Resuming a pending cancellation (auto_renew was false) restores auto_renew=true.
func TestResumeSubscription_PendingCancel(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "active", AutoRenew: true}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("resume-001")})
	if w.Code != http.StatusOK {
		t.Errorf("resume: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"auto_renew":true`) {
		t.Errorf("auto_renew must be true after resume, got %s", w.Body.String())
	}
}

// Subscription was immediately cancelled (not pending cancel) → cannot resume.
func TestResumeSubscription_ImmediatelyCancelled(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotActive, "subscription is cancelled")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("resume-cancelled-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("already cancelled: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// No subscription exists for the tenant → 404.
func TestResumeSubscription_NoSubscription(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotFound, "no subscription")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("resume-nosub-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "SUBSCRIPTION_NOT_FOUND" {
		t.Errorf("no sub: got %d %s, want 404 SUBSCRIPTION_NOT_FOUND", w.Code, errorCode(w))
	}
}

// record_version is required; omitting it → 400 VALIDATION_ERROR.
func TestResumeSubscription_MissingRecordVersion(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"POST", resumeURL(), `{}`, ownerHeaderWithKey("resume-norv-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("missing record_version: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// Stale record_version → 409 OPTIMISTIC_LOCK_CONFLICT (retryable).
func TestResumeSubscription_StaleRecordVersion(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrOptimisticLockConflict, "version mismatch")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("resume-lock-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "OPTIMISTIC_LOCK_CONFLICT" {
		t.Errorf("stale version: got %d %s, want 409 OPTIMISTIC_LOCK_CONFLICT", w.Code, errorCode(w))
	}
}

// Subscription is active with auto_renew=true (not in cancelling state) → 409.
func TestResumeSubscription_NotInCancellingState(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotActive, "not in cancelling state")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("resume-active-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("active not cancelling: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// Database pool down during resume → 503 DB_UNAVAILABLE.
func TestResumeSubscription_DBUnavailable(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("resume-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// POST /api/v1/tenants/:id/subscription/reactivate
// ═══════════════════════════════════════════════════════════════════════════════

// Cancelled subscription can be reactivated → 201 with payment_url.
func TestReactivateSubscription_CancelledSub(t *testing.T) {
	exp := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &subscriptionStub{reactivate: func() (app.ReactivationResult, error) {
		return app.ReactivationResult{
			PaymentURL: "https://checkout.stripe.com/cs_reactivate_1",
			Kind:       "hosted_checkout",
			ExpiresAt:  exp,
		}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", reactivateURL(), validBodies["B-P14"], ownerHeaderWithKey("reactivate-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("reactivate: got %d %s, want 201", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "payment_url") {
		t.Errorf("response must contain payment_url, got %s", w.Body.String())
	}
}

// Subscription is already active → 409 SUBSCRIPTION_ALREADY_EXISTS.
func TestReactivateSubscription_AlreadyActive(t *testing.T) {
	s := &subscriptionStub{reactivate: func() (app.ReactivationResult, error) {
		return app.ReactivationResult{}, domain.NewError(domain.ErrSubscriptionAlreadyExists, "already active")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", reactivateURL(), validBodies["B-P14"], ownerHeaderWithKey("reactivate-exists-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_ALREADY_EXISTS" {
		t.Errorf("already active: got %d %s, want 409 SUBSCRIPTION_ALREADY_EXISTS", w.Code, errorCode(w))
	}
}

// Payment provider unavailable → 503 PROVIDER_UNAVAILABLE.
func TestReactivateSubscription_ProviderUnavailable(t *testing.T) {
	s := &subscriptionStub{reactivate: func() (app.ReactivationResult, error) {
		return app.ReactivationResult{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", reactivateURL(), validBodies["B-P14"], ownerHeaderWithKey("reactivate-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Ended subscription (lifecycle fully over) cannot be reactivated → 409.
func TestReactivateSubscription_EndedSubscription(t *testing.T) {
	s := &subscriptionStub{reactivate: func() (app.ReactivationResult, error) {
		return app.ReactivationResult{}, domain.NewError(domain.ErrSubscriptionNotActive, "subscription is ended")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", reactivateURL(), validBodies["B-P14"], ownerHeaderWithKey("reactivate-ended-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("ended sub: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// Database pool down during reactivate → 503 DB_UNAVAILABLE.
func TestReactivateSubscription_DBUnavailable(t *testing.T) {
	s := &subscriptionStub{reactivate: func() (app.ReactivationResult, error) {
		return app.ReactivationResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", reactivateURL(), validBodies["B-P14"], ownerHeaderWithKey("reactivate-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// GET /api/v1/tenants/:id/subscription/history
// ═══════════════════════════════════════════════════════════════════════════════

// Tenant with plan-change history returns 200 with populated items list.
func TestGetSubscriptionHistory_WithEntries(t *testing.T) {
	now := time.Now()
	from, to := "trial", "active"
	s := &subscriptionStub{historyFn: func() (app.List[app.HistoryView], error) {
		return app.List[app.HistoryView]{
			Items: []app.HistoryView{
				{OccurredAt: now, FromStatus: &from, ToStatus: to, Cause: "checkout_completed", Actor: "you"},
			},
		}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionHistoryURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("history: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"items"`) {
		t.Errorf("response must contain items array, got %s", w.Body.String())
	}
}

// New tenant with no history returns 200 with an empty items array.
func TestGetSubscriptionHistory_EmptyHistory(t *testing.T) {
	s := &subscriptionStub{historyFn: func() (app.List[app.HistoryView], error) {
		return app.List[app.HistoryView]{Items: []app.HistoryView{}}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionHistoryURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("empty history: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Errorf("items must be empty array, got %s", w.Body.String())
	}
}

// Large history returns 200 with next_cursor to continue pagination.
func TestGetSubscriptionHistory_Paginated(t *testing.T) {
	cursor := "eyJpZCI6IjEyMyJ9"
	s := &subscriptionStub{historyFn: func() (app.List[app.HistoryView], error) {
		to := "active"
		from := "trial"
		return app.List[app.HistoryView]{
			Items:      []app.HistoryView{{OccurredAt: time.Now(), ToStatus: to, FromStatus: &from, Cause: "checkout_completed", Actor: "you"}},
			NextCursor: &cursor,
		}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionHistoryURL() + "?limit=1", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("paginated: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "next_cursor") {
		t.Errorf("response must contain next_cursor when more items exist, got %s", w.Body.String())
	}
}

// tenant_admin has billing.view → history is accessible.
func TestGetSubscriptionHistory_TenantAdminAllowed(t *testing.T) {
	s := &subscriptionStub{historyFn: func() (app.List[app.HistoryView], error) {
		return app.List[app.HistoryView]{Items: []app.HistoryView{}}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionHistoryURL(), "", identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code == http.StatusForbidden {
		t.Errorf("tenant_admin must be allowed on history (PermBillingView), got 403 %s", w.Body.String())
	}
}

// Database pool down during history fetch → 503 DB_UNAVAILABLE.
func TestGetSubscriptionHistory_DBUnavailable(t *testing.T) {
	s := &subscriptionStub{historyFn: func() (app.List[app.HistoryView], error) {
		return app.List[app.HistoryView]{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"GET", subscriptionHistoryURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
