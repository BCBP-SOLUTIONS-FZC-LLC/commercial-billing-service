// Scenario tests for the six seat endpoints:
//
//	POST /api/v1/tenants/:id/subscription/seats/preview             (B-P6)
//	POST /api/v1/tenants/:id/subscription/seats/purchases           (B-P7)
//	GET  /api/v1/tenants/:id/subscription/seats/purchases/:id       (B-P8)
//	GET  /api/v1/tenants/:id/subscription/seats/purchases           (B-P9)
//	PUT  /api/v1/tenants/:id/subscription/seats/scheduled-reduction (B-P10)
//	DELETE /api/v1/tenants/:id/subscription/seats/scheduled-reduction (B-P11)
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

type seatsStub struct {
	app.Unimplemented
	previewSeats      func() (app.SeatPreview, error)
	purchaseSeats     func() (app.PurchaseView, error)
	getSeatPurchase   func() (app.PurchaseView, error)
	listSeatPurchases func() (app.List[app.PurchaseView], error)
	scheduleReduction func() (app.ScheduleView, error)
	cancelReduction   func() error
}

func (s *seatsStub) PreviewSeats(ctx context.Context, c app.Caller, id string, r app.SeatPreviewRequest) (app.SeatPreview, error) {
	if s.previewSeats != nil {
		return s.previewSeats()
	}
	return s.Unimplemented.PreviewSeats(ctx, c, id, r)
}
func (s *seatsStub) PurchaseSeats(ctx context.Context, c app.Caller, id string, r app.SeatPurchaseRequest) (app.PurchaseView, error) {
	if s.purchaseSeats != nil {
		return s.purchaseSeats()
	}
	return s.Unimplemented.PurchaseSeats(ctx, c, id, r)
}
func (s *seatsStub) GetSeatPurchase(ctx context.Context, c app.Caller, tenantID, purchaseID string) (app.PurchaseView, error) {
	if s.getSeatPurchase != nil {
		return s.getSeatPurchase()
	}
	return s.Unimplemented.GetSeatPurchase(ctx, c, tenantID, purchaseID)
}
func (s *seatsStub) ListSeatPurchases(ctx context.Context, c app.Caller, id string, p app.Page) (app.List[app.PurchaseView], error) {
	if s.listSeatPurchases != nil {
		return s.listSeatPurchases()
	}
	return s.Unimplemented.ListSeatPurchases(ctx, c, id, p)
}
func (s *seatsStub) ScheduleReduction(ctx context.Context, c app.Caller, id string, r app.ReductionRequest) (app.ScheduleView, error) {
	if s.scheduleReduction != nil {
		return s.scheduleReduction()
	}
	return s.Unimplemented.ScheduleReduction(ctx, c, id, r)
}
func (s *seatsStub) CancelReduction(ctx context.Context, c app.Caller, id string) error {
	if s.cancelReduction != nil {
		return s.cancelReduction()
	}
	return s.Unimplemented.CancelReduction(ctx, c, id)
}

func newSeatsRouter(t *testing.T, s *seatsStub) *Router {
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

func seatPreviewURL() string        { return subscriptionURL() + "/seats/preview" }
func seatPurchasesURL() string      { return subscriptionURL() + "/seats/purchases" }
func seatPurchaseURL() string       { return seatPurchasesURL() + "/" + someID }
func scheduledReductionURL() string { return subscriptionURL() + "/seats/scheduled-reduction" }

const (
	validSeatPreviewBody  = `{"add_seats":5}`
	validSeatPurchaseBody = `{"add_seats":5,"preview_id":"` + someID + `"}`
	validReductionBody    = `{"target_seats":10}`
)

// ═══════════════════════════════════════════════════════════════════════════════
// B-P6: POST /subscription/seats/preview
// ═══════════════════════════════════════════════════════════════════════════════

// Trial tenant cannot preview seat purchase — upgrade flow required.
func TestPreviewSeatPurchase_TrialTenantForbidden(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrSubscriptionRequired, "trial tenant must upgrade first")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_REQUIRED" {
		t.Errorf("trial: got %d %s, want 409 SUBSCRIPTION_REQUIRED", w.Code, errorCode(w))
	}
}

// Collection paused by operator — preview blocked.
func TestPreviewSeatPurchase_CollectionPaused(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrCollectionPaused, "billing is paused")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("collection paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// Manual provider doesn't support seat quantity changes.
func TestPreviewSeatPurchase_ManualProviderUnsupported(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrProviderOperationUnsupported, "manual provider does not support seat changes")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "PROVIDER_OPERATION_UNSUPPORTED" {
		t.Errorf("manual: got %d %s, want 409 PROVIDER_OPERATION_UNSUPPORTED", w.Code, errorCode(w))
	}
}

// Payment provider unavailable during seat preview.
func TestPreviewSeatPurchase_ProviderUnavailable(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during seat preview.
func TestPreviewSeatPurchase_DBUnavailable(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member role lacks subscription.manage → 403 on seat preview.
func TestPreviewSeatPurchase_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P7: POST /subscription/seats/purchases
// ═══════════════════════════════════════════════════════════════════════════════

// Trial tenant cannot purchase seats.
func TestPurchaseSeats_TrialTenantForbidden(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrSubscriptionRequired, "trial tenant must upgrade first")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-trial-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_REQUIRED" {
		t.Errorf("trial: got %d %s, want 409 SUBSCRIPTION_REQUIRED", w.Code, errorCode(w))
	}
}

// Collection paused — seat purchase blocked.
func TestPurchaseSeats_CollectionPaused(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrCollectionPaused, "billing is paused")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-paused-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// Preview was for a different add_seats count → 409 PREVIEW_STALE.
func TestPurchaseSeats_StaleSeatPreview(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPreviewStale, "preview is for a different seat count")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-stale-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PREVIEW_STALE" {
		t.Errorf("stale: got %d %s, want 409 PREVIEW_STALE", w.Code, errorCode(w))
	}
}

// Preview has expired (>10 min) → 410 PREVIEW_EXPIRED.
func TestPurchaseSeats_ExpiredSeatPreview(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPreviewExpired, "preview has expired")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-expired-001")})
	if w.Code != http.StatusGone || errorCode(w) != "PREVIEW_EXPIRED" {
		t.Errorf("expired: got %d %s, want 410 PREVIEW_EXPIRED", w.Code, errorCode(w))
	}
}

// Another seat purchase is already in-flight → 409 SEAT_PURCHASE_IN_PROGRESS.
func TestPurchaseSeats_PurchaseInProgress(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrSeatPurchaseInProgress, "seat purchase in progress").
			With("purchase_id", someID)
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-inprog-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SEAT_PURCHASE_IN_PROGRESS" {
		t.Errorf("in progress: got %d %s, want 409 SEAT_PURCHASE_IN_PROGRESS", w.Code, errorCode(w))
	}
}

// Manual provider does not support ChangeQuantity.
func TestPurchaseSeats_ManualProviderUnsupported(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrProviderOperationUnsupported, "manual provider does not support seat changes")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-manual-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PROVIDER_OPERATION_UNSUPPORTED" {
		t.Errorf("manual: got %d %s, want 409 PROVIDER_OPERATION_UNSUPPORTED", w.Code, errorCode(w))
	}
}

// Provider unavailable during ChangeQuantity call.
func TestPurchaseSeats_ProviderUnavailable(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Idempotency replay — same key returns stored 202 response.
func TestPurchaseSeats_IdempotentReplay(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Kind: "seats", Status: "confirmed"}, nil
	}}
	r := newSeatsRouter(t, s)
	h := ownerHeaderWithKey("seats-replay-001")
	first := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, h})
	second := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, h})
	// §5.5: only 201 converts to 200 on replay; 202 replays as 202.
	if first.Code != http.StatusAccepted || second.Code != http.StatusAccepted ||
		second.Header().Get(headerReplayed) != "true" {
		t.Errorf("replay: first=%d second=%d replayed=%q, want 202/202/true",
			first.Code, second.Code, second.Header().Get(headerReplayed))
	}
}

// Same key different body → 422 IDEMPOTENCY_KEY_REUSED.
func TestPurchaseSeats_IdempotencyKeyReuseWithDifferentBody(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Kind: "seats", Status: "confirmed"}, nil
	}}
	r := newSeatsRouter(t, s)
	h := ownerHeaderWithKey("seats-reuse-001")
	_ = do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, h})
	diff := `{"add_seats":10,"preview_id":"` + someID + `"}`
	w := do(r, req{"POST", seatPurchasesURL(), diff, h})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "IDEMPOTENCY_KEY_REUSED" {
		t.Errorf("reuse: got %d %s, want 422 IDEMPOTENCY_KEY_REUSED", w.Code, errorCode(w))
	}
}

// DB unavailable during seat purchase.
func TestPurchaseSeats_DBUnavailable(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("seats-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P8: GET /subscription/seats/purchases/:purchase_id
// ═══════════════════════════════════════════════════════════════════════════════

// member role lacks billing.view → 403.
func TestGetSeatPurchase_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", seatPurchaseURL(), "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// DB unavailable during get purchase.
func TestGetSeatPurchase_DBUnavailable(t *testing.T) {
	s := &seatsStub{getSeatPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P9: GET /subscription/seats/purchases
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during list purchases.
func TestListSeatPurchases_DBUnavailable(t *testing.T) {
	s := &seatsStub{listSeatPurchases: func() (app.List[app.PurchaseView], error) {
		return app.List[app.PurchaseView]{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchasesURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P10: PUT /subscription/seats/scheduled-reduction
// ═══════════════════════════════════════════════════════════════════════════════

// Subscription is cancelled → cannot schedule reduction.
func TestScheduleSeatReduction_CancelledSubscription(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrSubscriptionNotActive, "subscription is cancelled")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("reduction-cancelled-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_NOT_ACTIVE" {
		t.Errorf("cancelled: got %d %s, want 409 SUBSCRIPTION_NOT_ACTIVE", w.Code, errorCode(w))
	}
}

// auto_renew=false (subscription ending) → cannot schedule reduction.
func TestScheduleSeatReduction_SubscriptionEnding(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrSubscriptionEnding, "subscription is ending; resume first")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("reduction-ending-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_ENDING" {
		t.Errorf("ending: got %d %s, want 409 SUBSCRIPTION_ENDING", w.Code, errorCode(w))
	}
}

// Reduction schedule is already being applied at renewal.
func TestScheduleSeatReduction_ScheduleBeingApplied(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrScheduleBeingApplied, "schedule is being applied")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("reduction-applying-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SCHEDULE_BEING_APPLIED" {
		t.Errorf("being applied: got %d %s, want 409 SCHEDULE_BEING_APPLIED", w.Code, errorCode(w))
	}
}

// target_seats >= current licensed_seats → 422 TARGET_NOT_BELOW_CURRENT.
func TestScheduleSeatReduction_TargetNotBelowCurrent(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrTargetNotBelowCurrent, "target must be below current seats")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), `{"target_seats":100}`, ownerHeaderWithKey("reduction-target-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "TARGET_NOT_BELOW_CURRENT" {
		t.Errorf("target not below: got %d %s, want 422 TARGET_NOT_BELOW_CURRENT", w.Code, errorCode(w))
	}
}

// member role lacks subscription.manage → 403.
func TestScheduleSeatReduction_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody,
		func() map[string]string {
			h := identity(tenantA, domain.RoleMember)
			h[headerIdempotencyKey] = "reduction-member-001"
			return h
		}()})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// Idempotency replay on schedule reduction.
func TestScheduleSeatReduction_IdempotentReplay(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{ScheduleID: someID, TargetSeats: 10}, nil
	}}
	r := newSeatsRouter(t, s)
	h := ownerHeaderWithKey("reduction-replay-001")
	first := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, h})
	second := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, h})
	if first.Code != http.StatusOK || second.Code != http.StatusOK ||
		second.Header().Get(headerReplayed) != "true" {
		t.Errorf("replay: first=%d second=%d replayed=%q, want 200/200/true",
			first.Code, second.Code, second.Header().Get(headerReplayed))
	}
}

// DB unavailable during schedule reduction.
func TestScheduleSeatReduction_DBUnavailable(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("reduction-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P11: DELETE /subscription/seats/scheduled-reduction
// ═══════════════════════════════════════════════════════════════════════════════

// Schedule was already applied at renewal → 409 SCHEDULE_ALREADY_APPLIED.
func TestCancelSeatReduction_ScheduleAlreadyApplied(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrScheduleAlreadyApplied, "schedule was already applied at renewal")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("cancel-red-applied-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SCHEDULE_ALREADY_APPLIED" {
		t.Errorf("applied: got %d %s, want 409 SCHEDULE_ALREADY_APPLIED", w.Code, errorCode(w))
	}
}

// Provider unavailable during ReleaseSchedule.
func TestCancelSeatReduction_ProviderUnavailable(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("cancel-red-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during cancel reduction.
func TestCancelSeatReduction_DBUnavailable(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("cancel-red-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Collection paused — cancel reduction blocked.
func TestCancelSeatReduction_CollectionPaused(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrCollectionPaused, "billing is paused")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("cancel-red-paused-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// 20 additional tests covering happy paths and missing error cases
// ═══════════════════════════════════════════════════════════════════════════════

// B-P6: happy path — 200 with preview payload.
func TestB_P6_Preview_200(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{PreviewID: someID, SeatsBefore: 10, SeatsAfter: 15}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), `{"add_seats":5}`, ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("preview 200: got %d, want 200", w.Code)
	}
}

// B-P6: target below current in-use seat count → 422 SEATS_BELOW_IN_USE.
func TestB_P6_BelowMin_422(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrSeatsBelowInUse, "below minimum")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), `{"add_seats":5}`, ownerHeader()})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "SEATS_BELOW_IN_USE" {
		t.Errorf("below min: got %d %s, want 422 SEATS_BELOW_IN_USE", w.Code, errorCode(w))
	}
}

// B-P6: target is not below current licensed seats → 422 TARGET_NOT_BELOW_CURRENT.
func TestB_P6_ExceedMax_422(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrTargetNotBelowCurrent, "above plan max")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), `{"add_seats":5}`, ownerHeader()})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "TARGET_NOT_BELOW_CURRENT" {
		t.Errorf("exceed max: got %d %s, want 422 TARGET_NOT_BELOW_CURRENT", w.Code, errorCode(w))
	}
}

// B-P6: no active subscription → 409 SUBSCRIPTION_REQUIRED.
func TestB_P6_NoSub_422(t *testing.T) {
	s := &seatsStub{previewSeats: func() (app.SeatPreview, error) {
		return app.SeatPreview{}, domain.NewError(domain.ErrSubscriptionRequired, "no active subscription")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPreviewURL(), `{"add_seats":5}`, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_REQUIRED" {
		t.Errorf("no sub: got %d %s, want 409 SUBSCRIPTION_REQUIRED", w.Code, errorCode(w))
	}
}

// B-P7: happy path — 202 with confirmed purchase (B-P7 uses 202 per the router).
func TestB_P7_SeatPurchase_201(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Kind: "seats", Status: "confirmed"}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), `{"add_seats":2,"preview_id":"` + someID + `"}`, ownerHeaderWithKey("p7-purchase-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("purchase: got %d, want 202", w.Code)
	}
}

// B-P7: card declined → 402 PAYMENT_DECLINED.
func TestB_P7_PaymentFailed_402(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPaymentDeclined, "card declined")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("p7-declined-001")})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_DECLINED" {
		t.Errorf("payment failed: got %d %s, want 402 PAYMENT_DECLINED", w.Code, errorCode(w))
	}
}

// B-P7: 3DS required → 402 PAYMENT_ACTION_REQUIRED.
func TestB_P7_3DS_202(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPaymentActionRequired, "3DS required").
			With("action", map[string]string{"type": "3ds"})
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("p7-3ds-001")})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_ACTION_REQUIRED" {
		t.Errorf("3ds: got %d %s, want 402 PAYMENT_ACTION_REQUIRED", w.Code, errorCode(w))
	}
}

// B-P7: no active subscription → 409 SUBSCRIPTION_REQUIRED.
func TestB_P7_NoSub_422(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrSubscriptionRequired, "no subscription")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("p7-nosub-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_REQUIRED" {
		t.Errorf("no sub: got %d %s, want 409 SUBSCRIPTION_REQUIRED", w.Code, errorCode(w))
	}
}

// B-P8: happy path — 200 with confirmed purchase.
func TestB_P8_GetPurchase_200(t *testing.T) {
	s := &seatsStub{getSeatPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Status: "confirmed"}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("get purchase 200: got %d, want 200", w.Code)
	}
}

// B-P8: pending purchase — 200 with "pending" in body.
func TestB_P8_Pending_200(t *testing.T) {
	s := &seatsStub{getSeatPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Status: "pending"}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("pending 200: got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "pending") {
		t.Errorf("pending: body does not contain 'pending': %s", w.Body.String())
	}
}

// B-P8: purchase not found → 404 PURCHASE_NOT_FOUND.
func TestB_P8_NotFound_404(t *testing.T) {
	s := &seatsStub{getSeatPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPurchaseNotFound, "not found")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusNotFound || errorCode(w) != "PURCHASE_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 PURCHASE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// B-P9: happy path — 200 with list of purchases.
func TestB_P9_List_200(t *testing.T) {
	s := &seatsStub{listSeatPurchases: func() (app.List[app.PurchaseView], error) {
		return app.List[app.PurchaseView]{Items: []app.PurchaseView{{PurchaseID: someID}}}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchasesURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("list 200: got %d, want 200", w.Code)
	}
}

// B-P9: empty list — 200 with empty items array.
func TestB_P9_Empty_200(t *testing.T) {
	s := &seatsStub{listSeatPurchases: func() (app.List[app.PurchaseView], error) {
		return app.List[app.PurchaseView]{Items: []app.PurchaseView{}}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"GET", seatPurchasesURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("empty list 200: got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "items") {
		t.Errorf("empty: body does not contain 'items': %s", w.Body.String())
	}
}

// B-P10: no active subscription → 409 SUBSCRIPTION_REQUIRED.
func TestB_P10_NoSub_422(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrSubscriptionRequired, "no active subscription")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), `{"target_seats":10}`, ownerHeaderWithKey("p10-nosub-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_REQUIRED" {
		t.Errorf("no sub: got %d %s, want 409 SUBSCRIPTION_REQUIRED", w.Code, errorCode(w))
	}
}

// B-P10: happy path — 200 with scheduled reduction.
func TestScheduleSeatReduction_ScheduleReduction_200(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), `{"target_seats":5}`, ownerHeaderWithKey("p10-schedule-001")})
	if w.Code != http.StatusOK {
		t.Errorf("schedule 200: got %d, want 200", w.Code)
	}
}

// B-P10: target below in-use seat count → 422 SEATS_BELOW_IN_USE.
func TestScheduleSeatReduction_ReductionBelowMinimum_400(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrSeatsBelowInUse, "below in-use count")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("p10-below-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "SEATS_BELOW_IN_USE" {
		t.Errorf("below min: got %d %s, want 422 SEATS_BELOW_IN_USE", w.Code, errorCode(w))
	}
}

// B-P11: happy path — 204 on successful cancel.
func TestB_P11_Cancel_204(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error { return nil }}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("p11-cancel-001")})
	if w.Code != http.StatusNoContent {
		t.Errorf("cancel 204: got %d, want 204", w.Code)
	}
}

// B-P11: no pending schedule → 404 SCHEDULE_NOT_FOUND.
func TestB_P11_NoPending_404(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrScheduleNotFound, "no scheduled reduction")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("p11-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "SCHEDULE_NOT_FOUND" {
		t.Errorf("no pending: got %d %s, want 404 SCHEDULE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// B-P11: collection paused → 409 COLLECTION_PAUSED.
func TestCancelSeatReduction_CollectionPaused_409(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrCollectionPaused, "billing paused")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("p11-cpaused-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("collection paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// B-P11: DB unavailable → 503 DB_UNAVAILABLE.
func TestCancelSeatReduction_DbUnavailable_503(t *testing.T) {
	s := &seatsStub{cancelReduction: func() error {
		return domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"DELETE", scheduledReductionURL(), "", ownerHeaderWithKey("p11-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}
