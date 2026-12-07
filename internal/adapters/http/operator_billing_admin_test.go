// Scenario tests for the operator billing admin endpoints:
//
//	POST /api/v1/operator/billing/reconciliation-runs            (B-O5)
//	GET  /api/v1/operator/billing/reconciliation-runs/:run_id    (B-O6)
//	POST /api/v1/operator/billing/plan-prices                    (B-O11)
//	POST /api/v1/operator/billing/token-packs                    (B-O12)
//	POST /api/v1/operator/billing/webhook-events/:p/:id/replay   (B-O13)
//	POST /api/v1/operator/billing/provider-certifications        (B-O14)
//	POST /api/v1/operator/billing/provider-certifications/:id/revoke  (B-O15)
//	POST /api/v1/operator/billing/provider-certifications/:id/review  (B-O17)
//	GET  /api/v1/operator/billing/reports/trial-addons           (B-O19)
package http

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── stub and router helpers ───────────────────────────────────────────────────

type billingAdminStub struct {
	app.Unimplemented
	startRecon      func() (app.ReconciliationRunView, error)
	getReconRun     func() (app.ReconciliationRunView, error)
	addPlanPrice    func() (app.PlanPriceView, error)
	upsertTokenPack func() (json.RawMessage, error)
	replayWebhook   func() error
	submitCert      func() (app.CertificationView, error)
	revokeCert      func() (app.CertificationView, error)
	reviewCert      func() (app.CertificationView, error)
	getTrialReport  func() (app.TrialAddonReportFile, error)
}

func (s *billingAdminStub) StartReconciliation(ctx context.Context, c app.Caller, r app.ReconciliationRequest) (app.ReconciliationRunView, error) {
	if s.startRecon != nil {
		return s.startRecon()
	}
	return s.Unimplemented.StartReconciliation(ctx, c, r)
}
func (s *billingAdminStub) GetReconciliationRun(ctx context.Context, c app.Caller, id string) (app.ReconciliationRunView, error) {
	if s.getReconRun != nil {
		return s.getReconRun()
	}
	return s.Unimplemented.GetReconciliationRun(ctx, c, id)
}
func (s *billingAdminStub) AddPlanPrice(ctx context.Context, c app.Caller, r app.PlanPriceRequest) (app.PlanPriceView, error) {
	if s.addPlanPrice != nil {
		return s.addPlanPrice()
	}
	return s.Unimplemented.AddPlanPrice(ctx, c, r)
}
func (s *billingAdminStub) UpsertTokenPack(ctx context.Context, c app.Caller, r app.TokenPackRequest) (json.RawMessage, error) {
	if s.upsertTokenPack != nil {
		return s.upsertTokenPack()
	}
	return s.Unimplemented.UpsertTokenPack(ctx, c, r)
}
func (s *billingAdminStub) ReplayWebhookEvent(ctx context.Context, c app.Caller, provider, id string, r app.OperatorReason) error {
	if s.replayWebhook != nil {
		return s.replayWebhook()
	}
	return s.Unimplemented.ReplayWebhookEvent(ctx, c, provider, id, r)
}
func (s *billingAdminStub) SubmitCertification(ctx context.Context, c app.Caller, r app.CertificationRequest) (app.CertificationView, error) {
	if s.submitCert != nil {
		return s.submitCert()
	}
	return s.Unimplemented.SubmitCertification(ctx, c, r)
}
func (s *billingAdminStub) RevokeCertification(ctx context.Context, c app.Caller, id string, r app.OperatorReason) (app.CertificationView, error) {
	if s.revokeCert != nil {
		return s.revokeCert()
	}
	return s.Unimplemented.RevokeCertification(ctx, c, id, r)
}
func (s *billingAdminStub) ReviewCertification(ctx context.Context, c app.Caller, id string, r app.ReviewRequest) (app.CertificationView, error) {
	if s.reviewCert != nil {
		return s.reviewCert()
	}
	return s.Unimplemented.ReviewCertification(ctx, c, id, r)
}
func (s *billingAdminStub) GetTrialAddonReport(ctx context.Context, c app.Caller, month string) (app.TrialAddonReportFile, error) {
	if s.getTrialReport != nil {
		return s.getTrialReport()
	}
	return s.Unimplemented.GetTrialAddonReport(ctx, c, month)
}

func newBillingAdminRouter(t *testing.T, s *billingAdminStub) *Router {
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

func billingAdminURL(suffix string) string { return "/api/v1/operator/billing" + suffix }

func pciReviewerWithKey(key string) map[string]string {
	h := identity(tenantA, "platform_operator,pci_owner_reviewer")
	h[headerIdempotencyKey] = key
	return h
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O5: POST /operator/billing/reconciliation-runs
// ═══════════════════════════════════════════════════════════════════════════════

// Reconciliation already running → 409 RECONCILIATION_RUNNING.
func TestStartReconciliation_AlreadyRunning(t *testing.T) {
	s := &billingAdminStub{startRecon: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{}, domain.NewError(domain.ErrReconciliationRunning, "a reconciliation is already running")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/reconciliation-runs"), validBodies["B-O5"], opWithKey("recon-running-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "RECONCILIATION_RUNNING" {
		t.Errorf("running: got %d %s, want 409 RECONCILIATION_RUNNING", w.Code, errorCode(w))
	}
}

// DB unavailable during reconciliation start.
func TestStartReconciliation_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{startRecon: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/reconciliation-runs"), validBodies["B-O5"], opWithKey("recon-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O6: GET /operator/billing/reconciliation-runs/:run_id
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during get reconciliation run.
func TestGetReconciliationRun_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{getReconRun: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reconciliation-runs/" + someID), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O11: POST /operator/billing/plan-prices
// ═══════════════════════════════════════════════════════════════════════════════

// Price ranges overlap with existing row → 409 PRICE_OVERLAP.
func TestAddPlanPrice_PriceOverlap(t *testing.T) {
	s := &billingAdminStub{addPlanPrice: func() (app.PlanPriceView, error) {
		return app.PlanPriceView{}, domain.NewError(domain.ErrPriceOverlap, "overlapping effective date range")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/plan-prices"), validBodies["B-O11"], opWithKey("price-overlap-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PRICE_OVERLAP" {
		t.Errorf("overlap: got %d %s, want 409 PRICE_OVERLAP", w.Code, errorCode(w))
	}
}

// DB unavailable during add plan price.
func TestAddPlanPrice_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{addPlanPrice: func() (app.PlanPriceView, error) {
		return app.PlanPriceView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/plan-prices"), validBodies["B-O11"], opWithKey("price-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O12: POST /operator/billing/token-packs
// ═══════════════════════════════════════════════════════════════════════════════

// Price overlap with existing token pack range → 409 PRICE_OVERLAP.
func TestUpsertTokenPack_PriceOverlap(t *testing.T) {
	s := &billingAdminStub{upsertTokenPack: func() (json.RawMessage, error) {
		return nil, domain.NewError(domain.ErrPriceOverlap, "overlapping effective date range")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/token-packs"), validBodies["B-O12"], opWithKey("pack-overlap-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PRICE_OVERLAP" {
		t.Errorf("overlap: got %d %s, want 409 PRICE_OVERLAP", w.Code, errorCode(w))
	}
}

// DB unavailable during upsert token pack.
func TestUpsertTokenPack_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{upsertTokenPack: func() (json.RawMessage, error) {
		return nil, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/token-packs"), validBodies["B-O12"], opWithKey("pack-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O13: POST /operator/billing/webhook-events/:provider/:id/replay
// ═══════════════════════════════════════════════════════════════════════════════

// Ledger event not found → 404 LEDGER_EVENT_NOT_FOUND.
func TestReplayWebhookEvent_EventNotFound(t *testing.T) {
	s := &billingAdminStub{replayWebhook: func() error {
		return domain.NewError(domain.ErrLedgerEventNotFound, "event not in ledger")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/webhook-events/stripe/evt_unknown/replay"), validBodies["B-O13"], opWithKey("replay-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "LEDGER_EVENT_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 LEDGER_EVENT_NOT_FOUND", w.Code, errorCode(w))
	}
}

// DB unavailable during webhook replay.
func TestReplayWebhookEvent_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{replayWebhook: func() error {
		return domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/webhook-events/stripe/evt_1/replay"), validBodies["B-O13"], opWithKey("replay-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O14: POST /operator/billing/provider-certifications
// ═══════════════════════════════════════════════════════════════════════════════

// Suite version mismatch → 422 SUITE_VERSION_MISMATCH.
func TestSubmitCertification_SuiteVersionMismatch(t *testing.T) {
	s := &billingAdminStub{submitCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrSuiteVersionMismatch, "suite version does not match")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications"), validBodies["B-O14"], opWithKey("cert-suite-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "SUITE_VERSION_MISMATCH" {
		t.Errorf("suite: got %d %s, want 422 SUITE_VERSION_MISMATCH", w.Code, errorCode(w))
	}
}

// Required test cases missing → 422 CERTIFICATION_INCOMPLETE.
func TestSubmitCertification_Incomplete(t *testing.T) {
	s := &billingAdminStub{submitCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrCertificationIncomplete, "required cases missing").
			With("missing_cases", []string{"create_subscription", "cancel_subscription"})
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications"), validBodies["B-O14"], opWithKey("cert-incomplete-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "CERTIFICATION_INCOMPLETE" {
		t.Errorf("incomplete: got %d %s, want 422 CERTIFICATION_INCOMPLETE", w.Code, errorCode(w))
	}
}

// DB unavailable during certification submit.
func TestSubmitCertification_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{submitCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications"), validBodies["B-O14"], opWithKey("cert-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O15: POST /operator/billing/provider-certifications/:id/revoke
// ═══════════════════════════════════════════════════════════════════════════════

// Revoking a non-passed cert → 409 CERTIFICATION_NOT_ACTIVE.
func TestRevokeCertification_NotActive(t *testing.T) {
	s := &billingAdminStub{revokeCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrCertificationNotActive, "certification is not active")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/revoke"), validBodies["B-O15"], opWithKey("revoke-notactive-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "CERTIFICATION_NOT_ACTIVE" {
		t.Errorf("not active: got %d %s, want 409 CERTIFICATION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// DB unavailable during revoke.
func TestRevokeCertification_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{revokeCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/revoke"), validBodies["B-O15"], opWithKey("revoke-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O17: POST /operator/billing/provider-certifications/:id/review
// ═══════════════════════════════════════════════════════════════════════════════

// Record is not in pending_review state → 409 CERTIFICATION_NOT_PENDING.
func TestReviewCertification_NotPending(t *testing.T) {
	s := &billingAdminStub{reviewCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrCertificationNotPending, "certification is not in pending_review state")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/review"), validBodies["B-O17"], pciReviewerWithKey("review-notpending-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "CERTIFICATION_NOT_PENDING" {
		t.Errorf("not pending: got %d %s, want 409 CERTIFICATION_NOT_PENDING", w.Code, errorCode(w))
	}
}

// DB unavailable during review.
func TestReviewCertification_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{reviewCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/review"), validBodies["B-O17"], pciReviewerWithKey("review-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O19: GET /operator/billing/reports/trial-addons
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during trial addon report fetch.
func TestGetTrialAddonReport_DBUnavailable(t *testing.T) {
	s := &billingAdminStub{getTrialReport: func() (app.TrialAddonReportFile, error) {
		return app.TrialAddonReportFile{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reports/trial-addons") + "?month=2026-11", "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
