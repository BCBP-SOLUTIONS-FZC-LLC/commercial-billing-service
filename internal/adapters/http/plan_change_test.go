// Scenario tests for the three plan-change endpoints:
//
//	POST /api/v1/tenants/:id/subscription/plan-change/preview  (B-P3)
//	POST /api/v1/tenants/:id/subscription/plan-change          (B-P4)
//	DELETE /api/v1/tenants/:id/subscription/plan-change        (B-P5)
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

type planChangeStub struct {
	app.Unimplemented
	previewPlanChange func() (app.PlanChangePreview, error)
	changePlan        func() (app.PlanChangeResult, error)
	cancelPlanChange  func() error
}

func (s *planChangeStub) PreviewPlanChange(ctx context.Context, c app.Caller, id string, r app.PlanChangePreviewRequest) (app.PlanChangePreview, error) {
	if s.previewPlanChange != nil {
		return s.previewPlanChange()
	}
	return s.Unimplemented.PreviewPlanChange(ctx, c, id, r)
}

func (s *planChangeStub) ChangePlan(ctx context.Context, c app.Caller, id string, r app.PlanChangeRequest) (app.PlanChangeResult, error) {
	if s.changePlan != nil {
		return s.changePlan()
	}
	return s.Unimplemented.ChangePlan(ctx, c, id, r)
}

func (s *planChangeStub) CancelPlanChange(ctx context.Context, c app.Caller, id string) error {
	if s.cancelPlanChange != nil {
		return s.cancelPlanChange()
	}
	return s.Unimplemented.CancelPlanChange(ctx, c, id)
}

func newPlanChangeRouter(t *testing.T, s *planChangeStub) *Router {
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

func previewPlanChangeURL() string { return subscriptionURL() + "/plan-change/preview" }
func planChangeURL() string        { return subscriptionURL() + "/plan-change" }
func cancelPlanChangeURL() string  { return planChangeURL() }

const (
	validPreviewBody    = `{"target_plan":"enterprise"}`
	validChangePlanBody = `{"target_plan":"enterprise","record_version":1,"preview_id":"` + someID + `"}`
)

// ═══════════════════════════════════════════════════════════════════════════════
// B-P3: POST /subscription/plan-change/preview
// ═══════════════════════════════════════════════════════════════════════════════

// Manual provider subscription cannot preview a plan change.
func TestPreviewPlanChange_ManualProviderUnsupported(t *testing.T) {
	s := &planChangeStub{previewPlanChange: func() (app.PlanChangePreview, error) {
		return app.PlanChangePreview{}, domain.NewError(domain.ErrProviderOperationUnsupported, "manual provider does not support plan changes")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", previewPlanChangeURL(), validPreviewBody, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "PROVIDER_OPERATION_UNSUPPORTED" {
		t.Errorf("manual provider: got %d %s, want 409 PROVIDER_OPERATION_UNSUPPORTED", w.Code, errorCode(w))
	}
}

// IAM I-18 unavailable during downgrade preview → 503 IAM_UNAVAILABLE.
func TestPreviewPlanChange_IAMUnavailableDuringDowngrade(t *testing.T) {
	s := &planChangeStub{previewPlanChange: func() (app.PlanChangePreview, error) {
		return app.PlanChangePreview{}, domain.NewError(domain.ErrIAMUnavailable, "I-18 unavailable")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", previewPlanChangeURL(), `{"target_plan":"starter"}`, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "IAM_UNAVAILABLE" {
		t.Errorf("IAM down: got %d %s, want 503 IAM_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Payment provider unavailable during upgrade preview → 503 PROVIDER_UNAVAILABLE.
func TestPreviewPlanChange_ProviderUnavailable(t *testing.T) {
	s := &planChangeStub{previewPlanChange: func() (app.PlanChangePreview, error) {
		return app.PlanChangePreview{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", previewPlanChangeURL(), validPreviewBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during preview → 503 DB_UNAVAILABLE.
func TestPreviewPlanChange_DBUnavailable(t *testing.T) {
	s := &planChangeStub{previewPlanChange: func() (app.PlanChangePreview, error) {
		return app.PlanChangePreview{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", previewPlanChangeURL(), validPreviewBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// tenant_admin lacks subscription.change_plan → 403 on preview.
func TestPreviewPlanChange_TenantAdminForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"POST", previewPlanChangeURL(), validPreviewBody, identity(tenantA, domain.RoleTenantAdmin)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("tenant_admin: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P4: POST /subscription/plan-change
// ═══════════════════════════════════════════════════════════════════════════════

// Manual provider subscription cannot execute a plan change.
func TestChangePlan_ManualProviderUnsupported(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrProviderOperationUnsupported, "manual provider does not support plan changes")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-manual-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PROVIDER_OPERATION_UNSUPPORTED" {
		t.Errorf("manual provider: got %d %s, want 409 PROVIDER_OPERATION_UNSUPPORTED", w.Code, errorCode(w))
	}
}

// Collection is paused by operator — plan change blocked.
func TestChangePlan_CollectionPaused(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrCollectionPaused, "billing is paused")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-paused-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("collection paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// Subscription is past_due → cannot change plan.
func TestChangePlan_PastDueSubscription(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrSubscriptionNotActive, "subscription is past_due")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-pastdue-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("past_due: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// Subscription is cancelled → cannot change plan.
func TestChangePlan_CancelledSubscription(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrSubscriptionNotActive, "subscription is cancelled")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-cancelled-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("cancelled: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// Another plan change is already in-flight → 409 PLAN_CHANGE_PENDING.
func TestChangePlan_AnotherChangePending(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrPlanChangePending, "another plan change is in-flight")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-pending-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PLAN_CHANGE_PENDING" {
		t.Errorf("already pending: got %d %s, want 409 PLAN_CHANGE_PENDING", w.Code, errorCode(w))
	}
}

// Upgrade preview_id was for a different plan → 409 PREVIEW_STALE.
func TestChangePlan_StalePlanPreview(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrPreviewStale, "preview is for a different plan")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-stale-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PREVIEW_STALE" {
		t.Errorf("stale preview: got %d %s, want 409 PREVIEW_STALE", w.Code, errorCode(w))
	}
}

// Upgrade preview has expired (10 min TTL) → 410 PREVIEW_EXPIRED.
func TestChangePlan_ExpiredPreview(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrPreviewExpired, "preview has expired")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-expired-001")})
	if w.Code != http.StatusGone || errorCode(w) != "PREVIEW_EXPIRED" {
		t.Errorf("expired preview: got %d %s, want 410 PREVIEW_EXPIRED", w.Code, errorCode(w))
	}
}

// record_version is required — omitting it → 400 VALIDATION_ERROR.
func TestChangePlan_MissingRecordVersion(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"target_plan":"enterprise","preview_id":"` + someID + `"}`
	w := do(r, req{"POST", planChangeURL(), body, ownerHeaderWithKey("change-norv-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("missing record_version: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// Stale record_version → 409 OPTIMISTIC_LOCK_CONFLICT.
func TestChangePlan_StaleRecordVersion(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrOptimisticLockConflict, "record_version mismatch")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-lock-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "OPTIMISTIC_LOCK_CONFLICT" {
		t.Errorf("stale rv: got %d %s, want 409 OPTIMISTIC_LOCK_CONFLICT", w.Code, errorCode(w))
	}
}

// Downgrade blocked by I-18 (SSO configured) → 409 PLAN_CHANGE_BLOCKED with blockers[].
func TestChangePlan_DowngradeBlockedByI18(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrPlanChangeBlocked, "Remove SSO or move users to local accounts before downgrading.").
			With("blockers", []map[string]string{{"code": "sso_idp_configured", "detail": "1 active SAML/OIDC IDP"}})
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), `{"target_plan":"starter","record_version":1}`, ownerHeaderWithKey("change-blocked-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PLAN_CHANGE_BLOCKED" {
		t.Errorf("I-18 blocked: got %d %s, want 409 PLAN_CHANGE_BLOCKED", w.Code, errorCode(w))
	}
	if !strings.Contains(w.Body.String(), "blockers") {
		t.Errorf("response must contain blockers extension field, got %s", w.Body.String())
	}
}

// I-18 returns 404 → 409 TENANT_NOT_KNOWN_TO_IAM.
func TestChangePlan_TenantNotKnownToIAM(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrTenantNotKnownToIAM, "tenant is not known to IAM")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), `{"target_plan":"starter","record_version":1}`, ownerHeaderWithKey("change-noiam-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "TENANT_NOT_KNOWN_TO_IAM" {
		t.Errorf("tenant unknown: got %d %s, want 409 TENANT_NOT_KNOWN_TO_IAM", w.Code, errorCode(w))
	}
}

// IAM I-18 unavailable during downgrade → 503 IAM_UNAVAILABLE.
func TestChangePlan_IAMUnavailableDuringDowngrade(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrIAMUnavailable, "I-18 unavailable")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), `{"target_plan":"starter","record_version":1}`, ownerHeaderWithKey("change-iam503-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "IAM_UNAVAILABLE" {
		t.Errorf("IAM down: got %d %s, want 503 IAM_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Provider unavailable during upgrade ChangePrice call → 503 PROVIDER_UNAVAILABLE.
func TestChangePlan_ProviderUnavailableDuringUpgrade(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-prov503-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Upgrade proration charge requires 3DS → 402 PAYMENT_ACTION_REQUIRED with client_action.
func TestChangePlan_Upgrade3DSRequired(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrPaymentActionRequired, "3DS required").
			With("action", map[string]string{"type": "3ds", "client_secret": "pi_secret_xxx"})
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-3ds-001")})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_ACTION_REQUIRED" {
		t.Errorf("3DS required: got %d %s, want 402 PAYMENT_ACTION_REQUIRED", w.Code, errorCode(w))
	}
}

// Idempotency replay — same key returns stored 202 response (Idempotent-Replayed: true).
func TestChangePlan_IdempotentReplay(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{ChangeID: someID, Direction: "upgrade", Status: "pending_payment"}, nil
	}}
	r := newPlanChangeRouter(t, s)
	h := ownerHeaderWithKey("change-replay-001")
	first := do(r, req{"POST", planChangeURL(), validChangePlanBody, h})
	second := do(r, req{"POST", planChangeURL(), validChangePlanBody, h})
	// §5.5: 201 replays as 200, but 202 replays as 202 (only 201→200 conversion)
	if first.Code != http.StatusAccepted || second.Code != http.StatusAccepted ||
		second.Header().Get(headerReplayed) != "true" {
		t.Errorf("replay: first=%d second=%d replayed=%q, want 202/202/true",
			first.Code, second.Code, second.Header().Get(headerReplayed))
	}
}

// Same key but different body → 422 IDEMPOTENCY_KEY_REUSED.
func TestChangePlan_IdempotencyKeyReuseWithDifferentBody(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{ChangeID: someID, Direction: "upgrade", Status: "applied"}, nil
	}}
	r := newPlanChangeRouter(t, s)
	h := ownerHeaderWithKey("change-reuse-001")
	_ = do(r, req{"POST", planChangeURL(), validChangePlanBody, h})
	diff := `{"target_plan":"starter","record_version":1}`
	w := do(r, req{"POST", planChangeURL(), diff, h})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "IDEMPOTENCY_KEY_REUSED" {
		t.Errorf("key reuse: got %d %s, want 422 IDEMPOTENCY_KEY_REUSED", w.Code, errorCode(w))
	}
}

// DB unavailable during plan change → 503 DB_UNAVAILABLE.
func TestChangePlan_DBUnavailable(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("change-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P5: DELETE /subscription/plan-change
// ═══════════════════════════════════════════════════════════════════════════════

// B-P5 only cancels scheduled downgrades — upgrade in pending_payment has no
// scheduled downgrade so returns 404 PLAN_CHANGE_NOT_FOUND.
func TestCancelPlanChange_NoPendingDowngrade(t *testing.T) {
	s := &planChangeStub{cancelPlanChange: func() error {
		return domain.NewError(domain.ErrPlanChangeNotFound, "no scheduled downgrade to cancel")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"DELETE", cancelPlanChangeURL(), "", ownerHeaderWithKey("cancel-pc-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "PLAN_CHANGE_NOT_FOUND" {
		t.Errorf("no downgrade: got %d %s, want 404 PLAN_CHANGE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// Provider unavailable during ReleaseSchedule → 503 PROVIDER_UNAVAILABLE.
func TestCancelPlanChange_ProviderUnavailableDuringRelease(t *testing.T) {
	s := &planChangeStub{cancelPlanChange: func() error {
		return domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"DELETE", cancelPlanChangeURL(), "", ownerHeaderWithKey("cancel-pc-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during cancel → 503 DB_UNAVAILABLE.
func TestCancelPlanChange_DBUnavailable(t *testing.T) {
	s := &planChangeStub{cancelPlanChange: func() error {
		return domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"DELETE", cancelPlanChangeURL(), "", ownerHeaderWithKey("cancel-pc-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
