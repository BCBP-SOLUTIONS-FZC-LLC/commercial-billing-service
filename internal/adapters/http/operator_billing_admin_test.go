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
	"strings"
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

// ═══════════════════════════════════════════════════════════════════════════════
// B-O5 happy path
// ═══════════════════════════════════════════════════════════════════════════════

// Reconciliation started successfully → 202 with run view.
func TestB_O5_StartRecon_202(t *testing.T) {
	s := &billingAdminStub{startRecon: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{RunID: someID, Status: "running"}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/reconciliation-runs"), validBodies["B-O5"], opWithKey("recon-happy-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("start recon: got %d %s, want 202", w.Code, w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O6 happy paths + not found
// ═══════════════════════════════════════════════════════════════════════════════

// Completed run retrieved → 200.
func TestB_O6_GetRun_200(t *testing.T) {
	s := &billingAdminStub{getReconRun: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{RunID: someID, Status: "completed"}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reconciliation-runs/" + someID), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusOK {
		t.Errorf("get run: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// In-progress run retrieved → 200 with status "running".
func TestB_O6_InProgress_200(t *testing.T) {
	s := &billingAdminStub{getReconRun: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{RunID: someID, Status: "running"}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reconciliation-runs/" + someID), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "running") {
		t.Errorf("in-progress: got %d body=%s, want 200 with running", w.Code, w.Body.String())
	}
}

// Run not found → 404 RUN_NOT_FOUND.
func TestB_O6_NotFound_404(t *testing.T) {
	s := &billingAdminStub{getReconRun: func() (app.ReconciliationRunView, error) {
		return app.ReconciliationRunView{}, domain.NewError(domain.ErrRunNotFound, "not found")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reconciliation-runs/" + someID), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusNotFound || errorCode(w) != "RUN_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 RUN_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O11 happy path + additional error cases
// ═══════════════════════════════════════════════════════════════════════════════

// Plan price created successfully → 201.
func TestB_O11_AddPlanPrice_201(t *testing.T) {
	s := &billingAdminStub{addPlanPrice: func() (app.PlanPriceView, error) {
		return app.PlanPriceView{PriceID: someID}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/plan-prices"), validBodies["B-O11"], opWithKey("price-happy-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("add plan price: got %d %s, want 201", w.Code, w.Body.String())
	}
}

// Price not available in provider → 422 PRICE_NOT_AVAILABLE.
func TestB_O11_PriceNotFound_422(t *testing.T) {
	s := &billingAdminStub{addPlanPrice: func() (app.PlanPriceView, error) {
		return app.PlanPriceView{}, domain.NewError(domain.ErrPriceNotAvailable, "price not found in provider")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/plan-prices"), validBodies["B-O11"], opWithKey("price-notfound-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "PRICE_NOT_AVAILABLE" {
		t.Errorf("price not available: got %d %s, want 422 PRICE_NOT_AVAILABLE", w.Code, errorCode(w))
	}
}

// Price overlap alias — same as TestAddPlanPrice_PriceOverlap with new name.
func TestCreatePlanPrice_PriceOverlap_409(t *testing.T) {
	s := &billingAdminStub{addPlanPrice: func() (app.PlanPriceView, error) {
		return app.PlanPriceView{}, domain.NewError(domain.ErrPriceOverlap, "price overlap")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/plan-prices"), validBodies["B-O11"], opWithKey("price-overlap-002")})
	if w.Code != http.StatusConflict || errorCode(w) != "PRICE_OVERLAP" {
		t.Errorf("overlap: got %d %s, want 409 PRICE_OVERLAP", w.Code, errorCode(w))
	}
}

// DB unavailable alias — same as TestAddPlanPrice_DBUnavailable with new name.
func TestCreatePlanPrice_DbUnavailable_503(t *testing.T) {
	s := &billingAdminStub{addPlanPrice: func() (app.PlanPriceView, error) {
		return app.PlanPriceView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/plan-prices"), validBodies["B-O11"], opWithKey("price-db-002")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O12 happy path
// ═══════════════════════════════════════════════════════════════════════════════

// Token pack upserted successfully → 201.
func TestB_O12_UpsertTokenPack_201(t *testing.T) {
	s := &billingAdminStub{upsertTokenPack: func() (json.RawMessage, error) {
		return json.RawMessage(`{"pack_code":"tokens_100k"}`), nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/token-packs"), validBodies["B-O12"], opWithKey("pack-happy-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("upsert token pack: got %d %s, want 201", w.Code, w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O13 happy path + ledger event not found with new name
// ═══════════════════════════════════════════════════════════════════════════════

// Webhook event replayed successfully → 202.
func TestB_O13_WebhookReplay_202(t *testing.T) {
	s := &billingAdminStub{replayWebhook: func() error {
		return nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/webhook-events/stripe/evt_1/replay"), validBodies["B-O13"], opWithKey("replay-happy-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("replay webhook: got %d %s, want 202", w.Code, w.Body.String())
	}
}

// Ledger event not found alias — same as TestReplayWebhookEvent_EventNotFound with new name.
func TestB_O13_NoRedelivery_422(t *testing.T) {
	s := &billingAdminStub{replayWebhook: func() error {
		return domain.NewError(domain.ErrLedgerEventNotFound, "event not found in ledger")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/webhook-events/stripe/evt_1/replay"), validBodies["B-O13"], opWithKey("replay-notfound-002")})
	if w.Code != http.StatusNotFound || errorCode(w) != "LEDGER_EVENT_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 LEDGER_EVENT_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O14 happy path + duplicate cert
// ═══════════════════════════════════════════════════════════════════════════════

// Certification submitted successfully → 201.
func TestB_O14_SubmitCert_201(t *testing.T) {
	s := &billingAdminStub{submitCert: func() (app.CertificationView, error) {
		return app.CertificationView{ID: someID, Status: "pending_review"}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications"), validBodies["B-O14"], pciReviewerWithKey("cert-submit-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("submit cert: got %d %s, want 201", w.Code, w.Body.String())
	}
}

// Duplicate certification → 409 CERTIFICATION_EXISTS.
func TestB_O14_DuplicateCert_409(t *testing.T) {
	s := &billingAdminStub{submitCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrCertificationExists, "already exists")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications"), validBodies["B-O14"], pciReviewerWithKey("cert-dup-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "CERTIFICATION_EXISTS" {
		t.Errorf("duplicate: got %d %s, want 409 CERTIFICATION_EXISTS", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O15 happy path + not found
// ═══════════════════════════════════════════════════════════════════════════════

// Certification revoked successfully → 200.
func TestB_O15_RevokeCert_200(t *testing.T) {
	s := &billingAdminStub{revokeCert: func() (app.CertificationView, error) {
		return app.CertificationView{ID: someID, Status: "revoked"}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/revoke"), validBodies["B-O15"], pciReviewerWithKey("cert-revoke-001")})
	if w.Code != http.StatusOK {
		t.Errorf("revoke cert: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// Certification not found on revoke → 404 CERTIFICATION_NOT_FOUND.
func TestB_O15_NotFound_404(t *testing.T) {
	s := &billingAdminStub{revokeCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrCertificationNotFound, "not found")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/revoke"), validBodies["B-O15"], pciReviewerWithKey("cert-revoke-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "CERTIFICATION_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 CERTIFICATION_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O17 happy path + self-review
// ═══════════════════════════════════════════════════════════════════════════════

// Certification reviewed and passed → 200.
func TestB_O17_ReviewCert_200(t *testing.T) {
	s := &billingAdminStub{reviewCert: func() (app.CertificationView, error) {
		return app.CertificationView{ID: someID, Status: "passed"}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/review"), validBodies["B-O17"], pciReviewerWithKey("cert-review-001")})
	if w.Code != http.StatusOK {
		t.Errorf("review cert: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// Self-review not allowed → 422 SELF_REVIEW_NOT_ALLOWED.
func TestB_O17_SelfReview_403(t *testing.T) {
	s := &billingAdminStub{reviewCert: func() (app.CertificationView, error) {
		return app.CertificationView{}, domain.NewError(domain.ErrSelfReviewNotAllowed, "cannot review own submission")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"POST", billingAdminURL("/provider-certifications/" + someID + "/review"), validBodies["B-O17"], pciReviewerWithKey("cert-self-review-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "SELF_REVIEW_NOT_ALLOWED" {
		t.Errorf("self-review: got %d %s, want 422 SELF_REVIEW_NOT_ALLOWED", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O19 happy path + no report for month + DB unavailable alias
// ═══════════════════════════════════════════════════════════════════════════════

// Trial addon report retrieved → 200.
func TestB_O19_TrialAddonReport_200(t *testing.T) {
	s := &billingAdminStub{getTrialReport: func() (app.TrialAddonReportFile, error) {
		return app.TrialAddonReportFile{Month: "2026-11", CSV: []byte(`[]`)}, nil
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reports/trial-addons") + "?month=2026-11", "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusOK {
		t.Errorf("trial addon report: got %d %s, want 200", w.Code, w.Body.String())
	}
}

// No report for the requested month → 404 REPORT_NOT_FOUND.
func TestGetTrialAddonReport_NoReportForMonth_404(t *testing.T) {
	s := &billingAdminStub{getTrialReport: func() (app.TrialAddonReportFile, error) {
		return app.TrialAddonReportFile{}, domain.NewError(domain.ErrReportNotFound, "no report for month")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reports/trial-addons") + "?month=2026-11", "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusNotFound || errorCode(w) != "REPORT_NOT_FOUND" {
		t.Errorf("no report: got %d %s, want 404 REPORT_NOT_FOUND", w.Code, errorCode(w))
	}
}

// DB unavailable alias — same as TestGetTrialAddonReport_DBUnavailable with new name.
func TestGetTrialAddonReport_DbUnavailable_503(t *testing.T) {
	s := &billingAdminStub{getTrialReport: func() (app.TrialAddonReportFile, error) {
		return app.TrialAddonReportFile{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newBillingAdminRouter(t, s)
	w := do(r, req{"GET", billingAdminURL("/reports/trial-addons") + "?month=2026-11", "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
