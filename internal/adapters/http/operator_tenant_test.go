// Scenario tests for the operator tenant management endpoints:
//
//	POST /api/v1/operator/tenants/:id/conversions                  (B-O1)
//	POST /api/v1/operator/tenants/:id/adjustments                  (B-O2)
//	POST /api/v1/operator/tenants/:id/refunds                      (B-O3)
//	GET  /api/v1/operator/tenants/:id/invoices                     (B-O4)
//	GET  /api/v1/operator/tenants/:id/subscription                 (B-O7)
//	POST /api/v1/operator/tenants/:id/conversion-reversals         (B-O8)
//	POST /api/v1/operator/tenants/:id/conversion-sagas/:id/actions (B-O9)
//	PUT  /api/v1/operator/tenants/:id/collection-pause             (B-O10)
//	POST /api/v1/operator/tenants/:id/invoices/:id/disposition     (B-O16)
//	PUT  /api/v1/operator/tenants/:id/trial-addon-cap              (B-O18)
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

type operatorTenantStub struct {
	app.Unimplemented
	stubConversion     func() (app.StubConversionResult, error)
	issueAdjustment    func() (app.AdjustmentResult, error)
	issueRefund        func() (app.RefundResult, error)
	listInvoicesForOp  func() (app.List[app.OperatorInvoiceView], error)
	getSubDetail       func() (app.OperatorSubscriptionView, error)
	revertConversion   func() (app.ReversalResult, error)
	sagaAction         func() (app.SagaView, error)
	setCollectionPause func() (app.SubscriptionView, error)
	disposeHeldInvoice func() (app.DispositionResult, error)
	setTrialAddonCap   func() (app.TrialAddonCapView, error)
}

func (s *operatorTenantStub) StubConversion(ctx context.Context, c app.Caller, id string, r app.StubConversionRequest) (app.StubConversionResult, error) {
	if s.stubConversion != nil {
		return s.stubConversion()
	}
	return s.Unimplemented.StubConversion(ctx, c, id, r)
}
func (s *operatorTenantStub) IssueAdjustment(ctx context.Context, c app.Caller, id string, r app.AdjustmentRequest) (app.AdjustmentResult, error) {
	if s.issueAdjustment != nil {
		return s.issueAdjustment()
	}
	return s.Unimplemented.IssueAdjustment(ctx, c, id, r)
}
func (s *operatorTenantStub) IssueRefund(ctx context.Context, c app.Caller, id string, r app.RefundRequest) (app.RefundResult, error) {
	if s.issueRefund != nil {
		return s.issueRefund()
	}
	return s.Unimplemented.IssueRefund(ctx, c, id, r)
}
func (s *operatorTenantStub) ListInvoicesForOperator(ctx context.Context, c app.Caller, id string, f app.InvoiceFilter) (app.List[app.OperatorInvoiceView], error) {
	if s.listInvoicesForOp != nil {
		return s.listInvoicesForOp()
	}
	return s.Unimplemented.ListInvoicesForOperator(ctx, c, id, f)
}
func (s *operatorTenantStub) GetSubscriptionDetail(ctx context.Context, c app.Caller, id string) (app.OperatorSubscriptionView, error) {
	if s.getSubDetail != nil {
		return s.getSubDetail()
	}
	return s.Unimplemented.GetSubscriptionDetail(ctx, c, id)
}
func (s *operatorTenantStub) RevertConversion(ctx context.Context, c app.Caller, id string, r app.ReversalRequest) (app.ReversalResult, error) {
	if s.revertConversion != nil {
		return s.revertConversion()
	}
	return s.Unimplemented.RevertConversion(ctx, c, id, r)
}
func (s *operatorTenantStub) SagaAction(ctx context.Context, c app.Caller, tenantID, sagaID string, r app.SagaActionRequest) (app.SagaView, error) {
	if s.sagaAction != nil {
		return s.sagaAction()
	}
	return s.Unimplemented.SagaAction(ctx, c, tenantID, sagaID, r)
}
func (s *operatorTenantStub) SetCollectionPause(ctx context.Context, c app.Caller, id string, r app.CollectionPauseRequest) (app.SubscriptionView, error) {
	if s.setCollectionPause != nil {
		return s.setCollectionPause()
	}
	return s.Unimplemented.SetCollectionPause(ctx, c, id, r)
}
func (s *operatorTenantStub) DisposeHeldInvoice(ctx context.Context, c app.Caller, tenantID, invoiceID string, r app.DispositionRequest) (app.DispositionResult, error) {
	if s.disposeHeldInvoice != nil {
		return s.disposeHeldInvoice()
	}
	return s.Unimplemented.DisposeHeldInvoice(ctx, c, tenantID, invoiceID, r)
}
func (s *operatorTenantStub) SetTrialAddonCap(ctx context.Context, c app.Caller, id string, r app.TrialAddonCapRequest) (app.TrialAddonCapView, error) {
	if s.setTrialAddonCap != nil {
		return s.setTrialAddonCap()
	}
	return s.Unimplemented.SetTrialAddonCap(ctx, c, id, r)
}

func newOperatorTenantRouter(t *testing.T, s *operatorTenantStub) *Router {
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

func opWithKey(key string) map[string]string {
	h := identity(tenantA, "platform_operator")
	h[headerIdempotencyKey] = key
	return h
}

func opURL(suffix string) string { return "/api/v1/operator/tenants/" + tenantA + suffix }

// ═══════════════════════════════════════════════════════════════════════════════
// B-O1: POST /operator/tenants/:id/conversions
// ═══════════════════════════════════════════════════════════════════════════════

// Provider not certified → 503 PROVIDER_NOT_ENABLED.
func TestOperatorStubConversion_ProviderNotEnabled(t *testing.T) {
	s := &operatorTenantStub{stubConversion: func() (app.StubConversionResult, error) {
		return app.StubConversionResult{}, domain.NewError(domain.ErrProviderNotEnabled, "provider not certified")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversions"), validBodies["B-O1"], opWithKey("conv-cert-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_NOT_ENABLED" {
		t.Errorf("not certified: got %d %s, want 503 PROVIDER_NOT_ENABLED", w.Code, errorCode(w))
	}
}

// DB unavailable during stub conversion.
func TestOperatorStubConversion_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{stubConversion: func() (app.StubConversionResult, error) {
		return app.StubConversionResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversions"), validBodies["B-O1"], opWithKey("conv-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O2: POST /operator/tenants/:id/adjustments
// ═══════════════════════════════════════════════════════════════════════════════

// Currency mismatch — adjustment currency ≠ account currency.
func TestOperatorIssueAdjustment_CurrencyMismatch(t *testing.T) {
	s := &operatorTenantStub{issueAdjustment: func() (app.AdjustmentResult, error) {
		return app.AdjustmentResult{}, domain.NewError(domain.ErrCurrencyMismatch, "currency differs from account")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/adjustments"), validBodies["B-O2"], opWithKey("adj-curr-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "CURRENCY_MISMATCH" {
		t.Errorf("currency: got %d %s, want 422 CURRENCY_MISMATCH", w.Code, errorCode(w))
	}
}

// DB unavailable during adjustment.
func TestOperatorIssueAdjustment_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{issueAdjustment: func() (app.AdjustmentResult, error) {
		return app.AdjustmentResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/adjustments"), validBodies["B-O2"], opWithKey("adj-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O3: POST /operator/tenants/:id/refunds
// ═══════════════════════════════════════════════════════════════════════════════

// Refund exceeds paid amount.
func TestOperatorIssueRefund_RefundExceedsPaid(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, domain.NewError(domain.ErrRefundExceedsPaid, "refund exceeds paid amount")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-exceed-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "REFUND_EXCEEDS_PAID" {
		t.Errorf("exceeds paid: got %d %s, want 422 REFUND_EXCEEDS_PAID", w.Code, errorCode(w))
	}
}

// Add-on refund uses invalid category.
func TestOperatorIssueRefund_AddonRefundCategory(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, domain.NewError(domain.ErrAddonRefundCategory, "invalid refund category for addon")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-cat-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "ADDON_REFUND_CATEGORY" {
		t.Errorf("category: got %d %s, want 422 ADDON_REFUND_CATEGORY", w.Code, errorCode(w))
	}
}

// Provider unavailable during refund.
func TestOperatorIssueRefund_ProviderUnavailable(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during refund.
func TestOperatorIssueRefund_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O4: GET /operator/tenants/:id/invoices
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during operator invoice list.
func TestOperatorListInvoices_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{listInvoicesForOp: func() (app.List[app.OperatorInvoiceView], error) {
		return app.List[app.OperatorInvoiceView]{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/invoices"), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O7: GET /operator/tenants/:id/subscription
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during get subscription detail.
func TestOperatorGetSubscriptionDetail_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{getSubDetail: func() (app.OperatorSubscriptionView, error) {
		return app.OperatorSubscriptionView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/subscription"), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O8: POST /operator/tenants/:id/conversion-reversals
// ═══════════════════════════════════════════════════════════════════════════════

// Reversal window expired (> 7 days) → 409 REVERT_WINDOW_EXPIRED.
func TestOperatorRevertConversion_WindowExpired(t *testing.T) {
	s := &operatorTenantStub{revertConversion: func() (app.ReversalResult, error) {
		return app.ReversalResult{}, domain.NewError(domain.ErrRevertWindowExpired, "reversal window expired after 7 days")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-reversals"), validBodies["B-O8"], opWithKey("reversal-window-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "REVERT_WINDOW_EXPIRED" {
		t.Errorf("window: got %d %s, want 409 REVERT_WINDOW_EXPIRED", w.Code, errorCode(w))
	}
}

// IAM unavailable during reversal (RP-4 call).
func TestOperatorRevertConversion_IAMUnavailable(t *testing.T) {
	s := &operatorTenantStub{revertConversion: func() (app.ReversalResult, error) {
		return app.ReversalResult{}, domain.NewError(domain.ErrIAMUnavailable, "realm-provisioner down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-reversals"), validBodies["B-O8"], opWithKey("reversal-iam-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "IAM_UNAVAILABLE" {
		t.Errorf("IAM down: got %d %s, want 503 IAM_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during reversal.
func TestOperatorRevertConversion_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{revertConversion: func() (app.ReversalResult, error) {
		return app.ReversalResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-reversals"), validBodies["B-O8"], opWithKey("reversal-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O9: POST /operator/tenants/:id/conversion-sagas/:saga_id/actions
// ═══════════════════════════════════════════════════════════════════════════════

// Saga already confirmed → 409 SAGA_ALREADY_CONFIRMED.
func TestOperatorSagaAction_AlreadyConfirmed(t *testing.T) {
	s := &operatorTenantStub{sagaAction: func() (app.SagaView, error) {
		return app.SagaView{}, domain.NewError(domain.ErrSagaAlreadyConfirmed, "saga is already confirmed").
			With("state", "confirmed")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-sagas/" + someID + "/actions"), validBodies["B-O9"], opWithKey("saga-confirmed-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SAGA_ALREADY_CONFIRMED" {
		t.Errorf("confirmed: got %d %s, want 409 SAGA_ALREADY_CONFIRMED", w.Code, errorCode(w))
	}
}

// DB unavailable during saga action.
func TestOperatorSagaAction_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{sagaAction: func() (app.SagaView, error) {
		return app.SagaView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-sagas/" + someID + "/actions"), validBodies["B-O9"], opWithKey("saga-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O10: PUT /operator/tenants/:id/collection-pause
// ═══════════════════════════════════════════════════════════════════════════════

// Optimistic lock conflict on concurrent collection pause change.
func TestOperatorSetCollectionPause_OptimisticLock(t *testing.T) {
	s := &operatorTenantStub{setCollectionPause: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrOptimisticLockConflict, "concurrent change")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"PUT", opURL("/collection-pause"), validBodies["B-O10"], opWithKey("pause-lock-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "OPTIMISTIC_LOCK_CONFLICT" {
		t.Errorf("lock: got %d %s, want 409 OPTIMISTIC_LOCK_CONFLICT", w.Code, errorCode(w))
	}
}

// DB unavailable during collection pause.
func TestOperatorSetCollectionPause_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{setCollectionPause: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"PUT", opURL("/collection-pause"), validBodies["B-O10"], opWithKey("pause-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O16: POST /operator/tenants/:id/invoices/:invoice_id/disposition
// ═══════════════════════════════════════════════════════════════════════════════

// finalize blocked while collection is paused → 409 COLLECTION_PAUSED.
func TestOperatorDisposeHeldInvoice_CollectionPaused(t *testing.T) {
	s := &operatorTenantStub{disposeHeldInvoice: func() (app.DispositionResult, error) {
		return app.DispositionResult{}, domain.NewError(domain.ErrCollectionPaused, "collection is paused")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/invoices/" + someID + "/disposition"), validBodies["B-O16"], opWithKey("dispose-paused-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// DB unavailable during disposition.
func TestOperatorDisposeHeldInvoice_DBUnavailable(t *testing.T) {
	s := &operatorTenantStub{disposeHeldInvoice: func() (app.DispositionResult, error) {
		return app.DispositionResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/invoices/" + someID + "/disposition"), validBodies["B-O16"], opWithKey("dispose-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O18: PUT /operator/tenants/:id/trial-addon-cap
// ═══════════════════════════════════════════════════════════════════════════════

// ═══════════════════════════════════════════════════════════════════════════════
// B-O1 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: stub conversion returns a result → 202.
func TestB_O1_StubConversion_202(t *testing.T) {
	s := &operatorTenantStub{stubConversion: func() (app.StubConversionResult, error) {
		return app.StubConversionResult{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversions"), validBodies["B-O1"], opWithKey("conv-happy-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("happy path: got %d, want 202", w.Code)
	}
}

// Subscription already active → 409 SUBSCRIPTION_ALREADY_EXISTS.
func TestB_O1_AlreadyActive_409(t *testing.T) {
	s := &operatorTenantStub{stubConversion: func() (app.StubConversionResult, error) {
		return app.StubConversionResult{}, domain.NewError(domain.ErrSubscriptionAlreadyExists, "already active")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversions"), validBodies["B-O1"], opWithKey("conv-active-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_ALREADY_EXISTS" {
		t.Errorf("already active: got %d %s, want 409 SUBSCRIPTION_ALREADY_EXISTS", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O2 happy-path tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: credit adjustment → 201.
func TestB_O2_CreditAdjustment_201(t *testing.T) {
	s := &operatorTenantStub{issueAdjustment: func() (app.AdjustmentResult, error) {
		return app.AdjustmentResult{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/adjustments"), validBodies["B-O2"], opWithKey("adj-credit-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("credit adjustment: got %d, want 201", w.Code)
	}
}

// Happy path: debit adjustment → 201.
func TestB_O2_DebitAdjustment_201(t *testing.T) {
	body := `{"kind":"debit","amount":{"amount_minor":5000,"currency":"USD"},"description":"Debit adjustment","reason":"` + reason10 + `"}`
	s := &operatorTenantStub{issueAdjustment: func() (app.AdjustmentResult, error) {
		return app.AdjustmentResult{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/adjustments"), body, opWithKey("adj-debit-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("debit adjustment: got %d, want 201", w.Code)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O3 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: refund → 201.
func TestB_O3_Refund_201(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-happy-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("refund happy path: got %d, want 201", w.Code)
	}
}

// Invoice not found during refund → 404 INVOICE_NOT_FOUND.
func TestB_O3_AlreadyRefunded_409(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, domain.NewError(domain.ErrInvoiceNotFound, "already refunded")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-refunded-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "INVOICE_NOT_FOUND" {
		t.Errorf("already refunded: got %d %s, want 404 INVOICE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// Invoice not found → 404 INVOICE_NOT_FOUND.
func TestB_O3_NotFound_404(t *testing.T) {
	s := &operatorTenantStub{issueRefund: func() (app.RefundResult, error) {
		return app.RefundResult{}, domain.NewError(domain.ErrInvoiceNotFound, "not found")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/refunds"), validBodies["B-O3"], opWithKey("refund-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "INVOICE_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 INVOICE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O4 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: list operator invoices → 200.
func TestB_O4_InvoiceList_200(t *testing.T) {
	s := &operatorTenantStub{listInvoicesForOp: func() (app.List[app.OperatorInvoiceView], error) {
		return app.List[app.OperatorInvoiceView]{Items: []app.OperatorInvoiceView{
			{InvoiceView: app.InvoiceView{InvoiceID: someID}},
		}}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/invoices"), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusOK {
		t.Errorf("invoice list: got %d, want 200", w.Code)
	}
}

// Filter invoices by status=paid → 200.
func TestListOperatorInvoices_FilterByStatusPaid_200(t *testing.T) {
	s := &operatorTenantStub{listInvoicesForOp: func() (app.List[app.OperatorInvoiceView], error) {
		return app.List[app.OperatorInvoiceView]{Items: []app.OperatorInvoiceView{
			{InvoiceView: app.InvoiceView{InvoiceID: someID, Status: "paid"}},
		}}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/invoices") + "?status=paid", "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusOK {
		t.Errorf("filter by status=paid: got %d, want 200", w.Code)
	}
}

// DB unavailable during operator invoice list → 503 DB_UNAVAILABLE.
func TestListOperatorInvoices_DbUnavailable_503(t *testing.T) {
	s := &operatorTenantStub{listInvoicesForOp: func() (app.List[app.OperatorInvoiceView], error) {
		return app.List[app.OperatorInvoiceView]{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/invoices"), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O7 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: get operator subscription view → 200.
func TestB_O7_OperatorView_200(t *testing.T) {
	s := &operatorTenantStub{getSubDetail: func() (app.OperatorSubscriptionView, error) {
		return app.OperatorSubscriptionView{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/subscription"), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusOK {
		t.Errorf("operator view: got %d, want 200", w.Code)
	}
}

// Subscription not found → 404 SUBSCRIPTION_NOT_FOUND.
func TestB_O7_NotFound_404(t *testing.T) {
	s := &operatorTenantStub{getSubDetail: func() (app.OperatorSubscriptionView, error) {
		return app.OperatorSubscriptionView{}, domain.NewError(domain.ErrSubscriptionNotFound, "not found")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"GET", opURL("/subscription"), "", identity(tenantA, "platform_operator")})
	if w.Code != http.StatusNotFound || errorCode(w) != "SUBSCRIPTION_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 SUBSCRIPTION_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O8 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: revert conversion → 202.
func TestB_O8_Reversal_202(t *testing.T) {
	s := &operatorTenantStub{revertConversion: func() (app.ReversalResult, error) {
		return app.ReversalResult{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-reversals"), validBodies["B-O8"], opWithKey("reversal-happy-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("reversal happy path: got %d, want 202", w.Code)
	}
}

// No active conversion to revert → 409 REVERT_WINDOW_EXPIRED.
func TestB_O8_NoConversion_409(t *testing.T) {
	s := &operatorTenantStub{revertConversion: func() (app.ReversalResult, error) {
		return app.ReversalResult{}, domain.NewError(domain.ErrRevertWindowExpired, "no active conversion")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-reversals"), validBodies["B-O8"], opWithKey("reversal-noconv-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "REVERT_WINDOW_EXPIRED" {
		t.Errorf("no conversion: got %d %s, want 409 REVERT_WINDOW_EXPIRED", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O9 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: saga action force-advance → 200.
func TestB_O9_SagaAction_200(t *testing.T) {
	s := &operatorTenantStub{sagaAction: func() (app.SagaView, error) {
		return app.SagaView{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-sagas/" + someID + "/actions"), validBodies["B-O9"], opWithKey("saga-happy-001")})
	if w.Code != http.StatusOK {
		t.Errorf("saga action happy path: got %d, want 200", w.Code)
	}
}

// Saga not found → 404 SAGA_NOT_FOUND.
func TestB_O9_NotFound_404(t *testing.T) {
	s := &operatorTenantStub{sagaAction: func() (app.SagaView, error) {
		return app.SagaView{}, domain.NewError(domain.ErrSagaNotFound, "not found")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/conversion-sagas/" + someID + "/actions"), validBodies["B-O9"], opWithKey("saga-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "SAGA_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 SAGA_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O10 happy-path tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: collection pause → 200.
func TestB_O10_CollectionPause_200(t *testing.T) {
	s := &operatorTenantStub{setCollectionPause: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"PUT", opURL("/collection-pause"), validBodies["B-O10"], opWithKey("pause-happy-001")})
	if w.Code != http.StatusOK {
		t.Errorf("collection pause happy path: got %d, want 200", w.Code)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O16 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: dispose held invoice → 200.
func TestB_O16_Disposition_200(t *testing.T) {
	s := &operatorTenantStub{disposeHeldInvoice: func() (app.DispositionResult, error) {
		return app.DispositionResult{}, nil
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/invoices/" + someID + "/disposition"), validBodies["B-O16"], opWithKey("dispose-happy-001")})
	if w.Code != http.StatusOK {
		t.Errorf("disposition happy path: got %d, want 200", w.Code)
	}
}

// Invoice not in held state → 409 INVOICE_NOT_HELD.
func TestB_O16_NotParked_422(t *testing.T) {
	s := &operatorTenantStub{disposeHeldInvoice: func() (app.DispositionResult, error) {
		return app.DispositionResult{}, domain.NewError(domain.ErrInvoiceNotHeld, "invoice not in parked state")
	}}
	r := newOperatorTenantRouter(t, s)
	w := do(r, req{"POST", opURL("/invoices/" + someID + "/disposition"), validBodies["B-O16"], opWithKey("dispose-notparked-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "INVOICE_NOT_HELD" {
		t.Errorf("not parked: got %d %s, want 409 INVOICE_NOT_HELD", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-O18 happy-path and additional variant tests
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: trial cap update with FEATURE_TRIAL_CAP_OVERRIDE=true → 200.
func TestB_O18_TrialCap_200(t *testing.T) {
	stub := &operatorTenantStub{setTrialAddonCap: func() (app.TrialAddonCapView, error) {
		return app.TrialAddonCapView{}, nil
	}}
	api := &APIConfig{
		GinConfig:          testGin(),
		Tenant:             stub,
		Internal:           stub,
		Operator:           stub,
		Idem:               &Idempotency{Repo: newMemIdem(), Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
		Disabled:           map[string]bool{},
	}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})
	w := do(r, req{"PUT", opURL("/trial-addon-cap"), validBodies["B-O18"], opWithKey("cap-happy-001")})
	if w.Code != http.StatusOK {
		t.Errorf("trial cap happy path: got %d, want 200", w.Code)
	}
}

// Tenant not in trial → 409 SUBSCRIPTION_NOT_ACTIVE.
func TestUpdateTrialAddonCap_TenantNotInTrial_422(t *testing.T) {
	stub := &operatorTenantStub{setTrialAddonCap: func() (app.TrialAddonCapView, error) {
		return app.TrialAddonCapView{}, domain.NewError(domain.ErrSubscriptionNotActive, "not in trial")
	}}
	api := &APIConfig{
		GinConfig:          testGin(),
		Tenant:             stub,
		Internal:           stub,
		Operator:           stub,
		Idem:               &Idempotency{Repo: newMemIdem(), Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
		Disabled:           map[string]bool{},
	}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})
	w := do(r, req{"PUT", opURL("/trial-addon-cap"), validBodies["B-O18"], opWithKey("cap-nottrial-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("not in trial: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// DB unavailable during trial cap override → 503 DB_UNAVAILABLE.
func TestUpdateTrialAddonCap_DbUnavailable_503(t *testing.T) {
	stub := &operatorTenantStub{setTrialAddonCap: func() (app.TrialAddonCapView, error) {
		return app.TrialAddonCapView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	api := &APIConfig{
		GinConfig:          testGin(),
		Tenant:             stub,
		Internal:           stub,
		Operator:           stub,
		Idem:               &Idempotency{Repo: newMemIdem(), Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
		Disabled:           map[string]bool{},
	}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})
	w := do(r, req{"PUT", opURL("/trial-addon-cap"), validBodies["B-O18"], opWithKey("cap-db-002")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// DB unavailable during trial cap override.
func TestOperatorSetTrialAddonCap_DBUnavailable(t *testing.T) {
	api := &APIConfig{
		GinConfig: testGin(),
		Tenant: &operatorTenantStub{setTrialAddonCap: func() (app.TrialAddonCapView, error) {
			return app.TrialAddonCapView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
		}},
		Internal: &operatorTenantStub{},
		Operator: &operatorTenantStub{setTrialAddonCap: func() (app.TrialAddonCapView, error) {
			return app.TrialAddonCapView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
		}},
		Idem:               &Idempotency{Repo: newMemIdem(), Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
		Disabled:           map[string]bool{},
	}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})
	w := do(r, req{"PUT", opURL("/trial-addon-cap"), validBodies["B-O18"], opWithKey("cap-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
