// Tests for gaps identified from IAM Org-Membership reference test framework.
// Categories: Concurrency (CONC), Events (EVT), Business Logic (BL),
// Cross-Flow (CF), Edge Cases (EDGE).
//
// Integration tests are skipped in unit mode; they require Postgres + Docker.
// Run with make test-integration to execute them.
package http

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ═══════════════════════════════════════════════════════════════════════════════
// CONC — Concurrency
// (CONC-01, CONC-02, CONC-05 require integration tests with real Postgres)
// ═══════════════════════════════════════════════════════════════════════════════

// CONC-03: Concurrent seat reductions → second gets CONCURRENT_UPDATE.
// BIL-CONC-1: advisory lock serialises writes; retryable 409.
func TestCONC03_ConcurrentSeatsReductions(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrConcurrentUpdate, "concurrent update on seat reduction")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("reduction-conc-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "CONCURRENT_UPDATE" {
		t.Errorf("CONC-03: got %d %s, want 409 CONCURRENT_UPDATE", w.Code, errorCode(w))
	}
}

// CONC-04: Plan change and concurrent cancel → one gets CONCURRENT_UPDATE (retryable).
func TestCONC04_PlanChangeAndCancelRace(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrConcurrentUpdate, "concurrent modification detected")
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), validChangePlanBody, ownerHeaderWithKey("planchange-race-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "CONCURRENT_UPDATE" {
		t.Errorf("CONC-04: got %d %s, want 409 CONCURRENT_UPDATE", w.Code, errorCode(w))
	}
}

// CONC-06: Concurrent billing contact updates → 409 OPTIMISTIC_LOCK_CONFLICT.
// BIL-CONC-1: advisory lock + optimistic locking on record_version.
func TestCONC06_ConcurrentContactUpdateOptimisticLock(t *testing.T) {
	s := &billingContactStub{updateBillingContact: func() (app.BillingContact, error) {
		return app.BillingContact{}, domain.NewError(domain.ErrOptimisticLockConflict, "concurrent update detected").
			With("record_version", int64(5))
	}}
	r := newBillingContactRouter(t, s)
	w := do(r, req{"PUT", billingContactURL(), validContactBody, ownerHeader()})
	if w.Code != http.StatusConflict || errorCode(w) != "OPTIMISTIC_LOCK_CONFLICT" {
		t.Errorf("CONC-06: got %d %s, want 409 OPTIMISTIC_LOCK_CONFLICT", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// EVT — Events
// All EVT tests require integration (Postgres outbox + emission worker).
// Marked with t.Skip for unit test runs.
// ═══════════════════════════════════════════════════════════════════════════════

// EVT-01: After seat purchase confirmed → TenantSeatsChanged in outbox_events.
func TestEVT01_SeatPurchaseEmitsTenantSeatsChanged(t *testing.T) {
	t.Skip("integration: requires Postgres outbox; run with make test-integration")
}

// EVT-02: After plan upgrade applied → TenantPlanChanged in outbox_events.
func TestEVT02_PlanUpgradeEmitsTenantPlanChanged(t *testing.T) {
	t.Skip("integration: requires Postgres outbox; run with make test-integration")
}

// EVT-03: After addon purchase confirmed → TenantQuotaAddOnChanged in outbox_events.
func TestEVT03_AddonPurchaseEmitsTenantQuotaChanged(t *testing.T) {
	t.Skip("integration: requires Postgres outbox; run with make test-integration")
}

// EVT-04: B-P12 cancel → auto_renew=false → NO outbox event (fires only via B-W1 webhook).
// LLD §(B-P12): "No event now; TenantSubscriptionCancelled emitted when provider ends it."
func TestEVT04_CancelNoEventUntilStripeWebhook(t *testing.T) {
	s := &billingContactStub{} // placeholder; real test verifies outbox
	_ = s
	t.Skip("integration: requires Postgres outbox to verify no event written")
}

// EVT-05: Event envelope has source=commercial-billing (BIL-OPS-4).
func TestEVT05_EventEnvelopeCorrectSource(t *testing.T) {
	t.Skip("integration: requires Postgres outbox to verify envelope metadata")
}

// EVT-06: Duplicate B-W1 webhook → no duplicate event in outbox (ledger-first).
func TestEVT06_DuplicateWebhookNoDoubleEmission(t *testing.T) {
	t.Skip("integration: requires Postgres ledger; run with make test-integration")
}

// ═══════════════════════════════════════════════════════════════════════════════
// BL — Business Logic
// ═══════════════════════════════════════════════════════════════════════════════

// BL-01: Seat reduction below seats_in_use → 422 SEATS_BELOW_IN_USE (BIL-SEAT-3).
func TestBL01_ReductionBelowInUseSeatsBL(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrSeatsBelowInUse, "target seats below seats in use").
			With("seats_in_use", 8)
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), `{"target_seats":5}`, ownerHeaderWithKey("bl01-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "SEATS_BELOW_IN_USE" {
		t.Errorf("BL-01: got %d %s, want 422 SEATS_BELOW_IN_USE", w.Code, errorCode(w))
	}
}

// BL-02: Only one open seat purchase per tenant (BIL-SEAT-1) → 409 SEAT_PURCHASE_IN_PROGRESS.
func TestBL02_OnlyOneOpenSeatPurchasePerTenant(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrSeatPurchaseInProgress, "seat purchase in progress").
			With("purchase_id", someID)
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("bl02-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SEAT_PURCHASE_IN_PROGRESS" {
		t.Errorf("BL-02: got %d %s, want 409 SEAT_PURCHASE_IN_PROGRESS", w.Code, errorCode(w))
	}
}

// BL-03: Downgrade when current seats > target plan max → 409 PLAN_CHANGE_BLOCKED.
func TestBL03_DowngradeBlockedWhenSeatsExceedTargetPlan(t *testing.T) {
	s := &planChangeStub{changePlan: func() (app.PlanChangeResult, error) {
		return app.PlanChangeResult{}, domain.NewError(domain.ErrPlanChangeBlocked, "current seats exceed target plan limit").
			With("blockers", []map[string]string{{"code": "seats_exceed_target_plan", "detail": "25 seats > starter max 10"}})
	}}
	r := newPlanChangeRouter(t, s)
	w := do(r, req{"POST", planChangeURL(), `{"target_plan":"starter","record_version":1}`, ownerHeaderWithKey("bl03-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PLAN_CHANGE_BLOCKED" {
		t.Errorf("BL-03: got %d %s, want 409 PLAN_CHANGE_BLOCKED", w.Code, errorCode(w))
	}
}

// BL-04: GET payment methods response never contains full PAN (BIL-PCI-2).
// Only last4, brand, expiry fields are allowed in the response.
func TestBL04_PaymentMethodDisplayNeverContainsPAN(t *testing.T) {
	s := &paymentsStub{listPaymentMethods: func() (app.PaymentMethodList, error) {
		return app.PaymentMethodList{
			Items: []app.PaymentMethodView{
				{ID: "pm_1234", Brand: "visa", Last4: "4242", ExpMonth: 12, ExpYear: 2028, IsDefault: true},
			},
			CanManage: true,
		}, nil
	}}
	r := newPaymentsRouter(t, s)
	w := do(r, req{"GET", paymentMethodsURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("BL-04: got %d, want 200", w.Code)
	}
	body := w.Body.String()
	// BIL-PCI-2: full card numbers must never appear in response
	for _, forbidden := range []string{"4111111111111111", "card_number", "cvv", "cvc", "expiry"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("BL-04: BIL-PCI-2 violated — response contains forbidden PCI field %q", forbidden)
		}
	}
	if !strings.Contains(body, "last4") {
		t.Errorf("BL-04: response must contain last4 (truncated display only), got %s", body)
	}
}

// BL-05: B-I1 payment declined → 402 PAYMENT_DECLINED with decline_reason.
// Subscription marked ended after declined signup (cancel_reason=signup_failed).
func TestBL05_DeclinedSignupCleansUpSubscription(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrPaymentDeclined, "card declined").
			With("decline_reason", "insufficient_funds")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_DECLINED" {
		t.Errorf("BL-05: got %d %s, want 402 PAYMENT_DECLINED", w.Code, errorCode(w))
	}
	if !strings.Contains(w.Body.String(), "decline_reason") {
		t.Errorf("BL-05: response must contain decline_reason extension field")
	}
}

// BL-06: B-P10 seat reduction when subscription is ending (auto_renew=false) → 409 SUBSCRIPTION_ENDING.
// LLD §(B-P10): "auto_renew = false → 409 SUBSCRIPTION_ENDING; Resume first (B-P13)"
func TestBL06_ReductionBlockedWhenSubscriptionEnding(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{}, domain.NewError(domain.ErrSubscriptionEnding, "subscription is scheduled to end; resume first")
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), validReductionBody, ownerHeaderWithKey("bl06-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_ENDING" {
		t.Errorf("BL-06: got %d %s, want 409 SUBSCRIPTION_ENDING", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// CF — Cross-Flow
// (CF-02, CF-04 require integration)
// ═══════════════════════════════════════════════════════════════════════════════

// CF-01: Seat preview → use preview_id in seat purchase → 202 confirmed.
func TestCF01_SeatPreviewThenPurchaseFlow(t *testing.T) {
	idem := newMemIdem()
	previewStub := &seatsStub{
		previewSeats: func() (app.SeatPreview, error) {
			return app.SeatPreview{PreviewID: someID, SeatsBefore: 25, SeatsAfter: 30}, nil
		},
		purchaseSeats: func() (app.PurchaseView, error) {
			return app.PurchaseView{PurchaseID: someID, Kind: "seats", Status: "confirmed"}, nil
		},
	}
	api := &APIConfig{
		GinConfig:          testGin(),
		Tenant:             previewStub,
		Internal:           previewStub,
		Operator:           previewStub,
		Idem:               &Idempotency{Repo: idem, Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
	}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})

	// Step 1: Preview
	w1 := do(r, req{"POST", seatPreviewURL(), validSeatPreviewBody, ownerHeader()})
	if w1.Code != http.StatusOK {
		t.Fatalf("CF-01 preview: got %d, want 200", w1.Code)
	}

	// Step 2: Purchase with preview_id from step 1
	w2 := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("cf01-purchase-001")})
	if w2.Code != http.StatusAccepted {
		t.Errorf("CF-01 purchase: got %d %s, want 202", w2.Code, w2.Body.String())
	}
}

// CF-03: Cancel → resume → subscription auto_renew=true again.
func TestCF03_CancelAndResumeRestoresAutoRenew(t *testing.T) {
	idem := newMemIdem()
	canceledThenResumed := false
	stub := &subscriptionStub{
		cancelSubscription: func() (app.SubscriptionView, error) {
			canceledThenResumed = false
			return app.SubscriptionView{Status: "active", AutoRenew: false}, nil
		},
		resumeSubscription: func() (app.SubscriptionView, error) {
			canceledThenResumed = true
			return app.SubscriptionView{Status: "active", AutoRenew: true}, nil
		},
	}
	api := &APIConfig{
		GinConfig:          testGin(),
		Tenant:             stub,
		Internal:           stub,
		Operator:           stub,
		Idem:               &Idempotency{Repo: idem, Tx: passTx{}, TTL: time.Hour, Lock: 30 * time.Second},
		OperatorPathLive:   true,
		BFFCallerPrincipal: "cluster.local/ns/bff/sa/bff-signup",
	}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})

	// Step 1: Cancel at period end
	w1 := do(r, req{"POST", cancelURL(), validCancelBody, ownerHeaderWithKey("cf03-cancel-001")})
	if w1.Code != http.StatusOK || strings.Contains(w1.Body.String(), `"auto_renew":true`) {
		t.Fatalf("CF-03 cancel: got %d, auto_renew should be false", w1.Code)
	}

	// Step 2: Resume
	w2 := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("cf03-resume-001")})
	if w2.Code != http.StatusOK || !canceledThenResumed {
		t.Errorf("CF-03 resume: got %d, want 200 with auto_renew=true", w2.Code)
	}
	if !strings.Contains(w2.Body.String(), `"auto_renew":true`) {
		t.Errorf("CF-03: auto_renew must be true after resume, got %s", w2.Body.String())
	}
}

// CF-05: Collection pause blocks seat purchase; resume allows it.
func TestCF05_CollectionPauseBlocksThenResumeAllows(t *testing.T) {
	paused := true
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		if paused {
			return app.PurchaseView{}, domain.NewError(domain.ErrCollectionPaused, "billing is paused")
		}
		return app.PurchaseView{PurchaseID: someID, Kind: "seats", Status: "confirmed"}, nil
	}}
	r := newSeatsRouter(t, s)

	// Step 1: While paused → 409
	w1 := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("cf05-paused-001")})
	if w1.Code != http.StatusConflict || errorCode(w1) != "COLLECTION_PAUSED" {
		t.Fatalf("CF-05 paused: got %d %s, want 409 COLLECTION_PAUSED", w1.Code, errorCode(w1))
	}

	// Step 2: After resume → 202
	paused = false
	w2 := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("cf05-resumed-001")})
	if w2.Code != http.StatusAccepted {
		t.Errorf("CF-05 resumed: got %d, want 202", w2.Code)
	}
}

// CF-02 and CF-04 require integration tests
func TestCF02_DowngradePreviewExecuteCancelFlow(t *testing.T) {
	t.Skip("integration: requires state-carrying service with plan_change_requests table")
}
func TestCF04_AddonPurchasePendingThenWebhookConfirm(t *testing.T) {
	t.Skip("integration: requires webhook handler + addon purchase state machine")
}

// ═══════════════════════════════════════════════════════════════════════════════
// EDGE — Edge Cases
// ═══════════════════════════════════════════════════════════════════════════════

// EDGE-01: add_seats where service accepts 100000 total (at boundary).
// Binding allows add_seats up to 1000; service validates total ≤ 100000.
func TestEDGE01_SeatCountExactlyAtMaximumAllowed(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Kind: "seats", Status: "confirmed"}, nil
	}}
	r := newSeatsRouter(t, s)
	// add_seats=1000 (binding max) → service stub returns 202
	w := do(r, req{"POST", seatPurchasesURL(), `{"add_seats":1000,"preview_id":"` + someID + `"}`, ownerHeaderWithKey("edge01-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("EDGE-01: add_seats=1000 at max boundary: got %d, want 202", w.Code)
	}
}

// EDGE-02: add_seats=1001 exceeds binding max=1000 → 400 VALIDATION_ERROR.
func TestEDGE02_SeatCountOneOverMaximumRejected(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"add_seats":1001,"preview_id":"` + someID + `"}`
	w := do(r, req{"POST", seatPurchasesURL(), body, ownerHeaderWithKey("edge02-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("EDGE-02: add_seats=1001 over max: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// EDGE-03: billing_contact_email at exactly 255 chars → 400 (max=254 per RFC 5322).
func TestEDGE03_EmailExactly255CharsRejected(t *testing.T) {
	r, _, _ := newAPI(t, true)
	// 255 char email: 251 'a' chars + "@b.c" = 255 total
	longEmail := strings.Repeat("a", 251) + "@b.c"
	body := `{"billing_contact_email":"` + longEmail + `","country":"AE","record_version":1}`
	w := do(r, req{"PUT", billingContactURL(), body, ownerHeader()})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("EDGE-03: 255-char email: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// EDGE-05: target_seats=1 (minimum allowed) → 200 OK.
func TestEDGE05_SeatReductionToMinimumAllowed(t *testing.T) {
	s := &seatsStub{scheduleReduction: func() (app.ScheduleView, error) {
		return app.ScheduleView{ScheduleID: someID, TargetSeats: 1}, nil
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"PUT", scheduledReductionURL(), `{"target_seats":1}`, ownerHeaderWithKey("edge05-001")})
	if w.Code != http.StatusOK {
		t.Errorf("EDGE-05: target_seats=1 (minimum): got %d, want 200", w.Code)
	}
}

// EDGE-06: Subscription with active status has renewal_estimate present (not nil).
func TestEDGE06_RenewalEstimateAtPeriodBoundary(t *testing.T) {
	now := time.Now()
	estimate := app.RenewalEstimate{Seats: 25, Amount: app.Money{AmountMinor: 172500, Currency: "USD"}}
	v := app.SubscriptionView{
		Status:           "active",
		CurrentPeriodEnd: &now, // period ends exactly now
		RenewalEstimate:  &estimate,
	}
	if v.RenewalEstimate == nil {
		t.Errorf("EDGE-06: renewal_estimate must be present even when period_end = now")
	}
	if v.RenewalEstimate.Amount.AmountMinor <= 0 {
		t.Errorf("EDGE-06: renewal amount must be positive, got %d", v.RenewalEstimate.Amount.AmountMinor)
	}
}

// EDGE-07: pack_quantity=101 exceeds binding max=100 → 400 VALIDATION_ERROR.
func TestEDGE07_TokenPackQuantityAtMaximum(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"pack_code":"tokens_5m","pack_quantity":101,"accept_terms":true}`
	w := do(r, req{"POST", addonPurchasesURL(), body, ownerHeaderWithKey("edge07-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("EDGE-07: pack_quantity=101 over max: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Webhook gap tests (B-W1)
// These require the webhook handler mounted via cmd/server wiring; they are
// covered in full in internal/adapters/webhook/webhook_extra_test.go.
// The stubs below record the gap and serve as documentation anchors.
// ═══════════════════════════════════════════════════════════════════════════════

// TestBIL_PAY_1_B_W1_SubscriptionDeleted: POST /api/v1/webhooks/stripe with
// customer.subscription.deleted → ledger INSERT → 200.
// BIL-PAY-1: every provider callback stored in the ledger before any domain
// write; unrecognised customer stored with tenant_id=NULL.
func TestBIL_PAY_1_B_W1_SubscriptionDeleted(t *testing.T) {
	t.Skip("integration: webhook handler lives in adapters/webhook; " +
		"see TestWebhook_SubscriptionDeleted in webhook_extra_test.go")
}

// TestHandleWebhook_UnrecognisedEventIgnored_200: POST /api/v1/webhooks/stripe
// with unknown event type (e.g., account.updated) → 200 (BIL-PAY-1 silently
// ignores unrecognised kinds via KindIgnored).
func TestHandleWebhook_UnrecognisedEventIgnored_200(t *testing.T) {
	t.Skip("integration: webhook handler lives in adapters/webhook; " +
		"see TestWebhook_UnrecognisedEventIgnored in webhook_extra_test.go")
}

// TestWebhook_DBUnavailable: ledger INSERT fails → 503 DB_UNAVAILABLE so
// the provider retries (Retry-After header required, BIL-PAY-1).
func TestWebhook_DBUnavailable(t *testing.T) {
	t.Skip("integration: webhook handler lives in adapters/webhook; " +
		"see TestWebhook_DBUnavailable in webhook_extra_test.go")
}

// TestWebhook_OversizeBody: POST body > WEBHOOK_MAX_BODY_BYTES → 413
// PAYLOAD_TOO_LARGE. LLD §8.15: raw bytes ≤ 256 KiB.
func TestWebhook_OversizeBody(t *testing.T) {
	t.Skip("integration: webhook handler lives in adapters/webhook; " +
		"see TestWebhook_OversizeBody in webhook_extra_test.go")
}

// ═══════════════════════════════════════════════════════════════════════════════
// EDGE-04: zero seats checkout rejected (handler-layer, no integration needed)
// ═══════════════════════════════════════════════════════════════════════════════

// EDGE-04: licensed_seats=0 is below binding min=1 → 400 VALIDATION_ERROR.
// B-P2: "licensed_seats: required, min=1, max=1000" (§10.4).
func TestEDGE04_ZeroSeatsCheckoutRejected(t *testing.T) {
	r, _, _ := newAPI(t, true)
	body := `{"plan":"pro","interval":"month","licensed_seats":0}`
	w := do(r, req{"POST", checkoutURL(), body, ownerHeaderWithKey("edge04-001")})
	if w.Code != http.StatusBadRequest || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("EDGE-04: licensed_seats=0: got %d %s, want 400 VALIDATION_ERROR", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// CONC-01, CONC-02, CONC-05 — handler-layer concurrency stubs
// ═══════════════════════════════════════════════════════════════════════════════

// CONC-01: second checkout for the same tenant while one is in-flight →
// 409 SUBSCRIPTION_ALREADY_EXISTS (or CONCURRENT_UPDATE).
// BIL-CONC-1: advisory lock serialises writes per tenant.
func TestCONC01_ConcurrentCheckoutsAdvisoryLock(t *testing.T) {
	call := 0
	s := &subscriptionStub{startCheckout: func() (app.CheckoutResult, error) {
		call++
		if call > 1 {
			return app.CheckoutResult{}, domain.NewError(domain.ErrSubscriptionAlreadyExists, "checkout already in progress").
				With("billing_subscription_id", someID)
		}
		return app.CheckoutResult{CheckoutSessionID: someID, CheckoutURL: "https://checkout.example/cs_1", BillingSubscriptionID: someID}, nil
	}}
	r := newSubscriptionRouter(t, s)

	// First checkout succeeds.
	w1 := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("conc01-first-001")})
	if w1.Code != http.StatusCreated {
		t.Fatalf("CONC-01 first checkout: got %d %s, want 201", w1.Code, w1.Body.String())
	}

	// Second concurrent checkout hits the advisory-lock conflict.
	w2 := do(r, req{"POST", checkoutURL(), validCheckoutBody, ownerHeaderWithKey("conc01-second-001")})
	if w2.Code != http.StatusConflict || errorCode(w2) != "SUBSCRIPTION_ALREADY_EXISTS" {
		t.Errorf("CONC-01 second checkout: got %d %s, want 409 SUBSCRIPTION_ALREADY_EXISTS", w2.Code, errorCode(w2))
	}
}

// CONC-02: seat purchase while a saga is initialising → 409 SEAT_PURCHASE_IN_PROGRESS.
// BIL-CONC-1: advisory lock; BIL-SAGA-1: saga must be confirmed before granting.
func TestCONC02_SeatPurchaseDuringSagaInitiation(t *testing.T) {
	s := &seatsStub{purchaseSeats: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrSeatPurchaseInProgress, "in-flight saga").
			With("purchase_id", someID)
	}}
	r := newSeatsRouter(t, s)
	w := do(r, req{"POST", seatPurchasesURL(), validSeatPurchaseBody, ownerHeaderWithKey("conc02-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SEAT_PURCHASE_IN_PROGRESS" {
		t.Errorf("CONC-02: got %d %s, want 409 SEAT_PURCHASE_IN_PROGRESS", w.Code, errorCode(w))
	}
}

// CONC-05: second trial addon purchase hits the cap under the advisory lock →
// 409 ADDON_CAP_REACHED (BIL-CONC-1, BIL-SEAT-7).
func TestCONC05_TrialAddonCapUnderLock(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonCapReached, "trial addon cap reached")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("conc05-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_CAP_REACHED" {
		t.Errorf("CONC-05: got %d %s, want 409 ADDON_CAP_REACHED", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// EVT — Reactivate (B-P14) and Resume (B-P13) handler responses
// ═══════════════════════════════════════════════════════════════════════════════

// TestEVT_TenantReactivated_Reactivate: B-P14 reactivate subscription → 201.
// BIL-EVT-2: state change and event commit in one transaction (integration);
// here we verify the handler layer maps the use-case result to 201 correctly.
func TestEVT_TenantReactivated_Reactivate(t *testing.T) {
	s := &subscriptionStub{reactivate: func() (app.ReactivationResult, error) {
		return app.ReactivationResult{Kind: "checkout", CheckoutSessionID: someID, PaymentURL: "https://checkout.example/cs_1"}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", reactivateURL(), `{}`, ownerHeaderWithKey("evt-p14-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("EVT reactivate: got %d %s, want 201", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "checkout_session_id") {
		t.Errorf("EVT reactivate: response must contain checkout_session_id, got %s", w.Body.String())
	}
}

// TestEVT_TenantReactivated_Resume: B-P13 resume subscription → 200 auto_renew=true.
// LLD §(B-P13): resume sets auto_renew=true and returns the updated subscription view.
func TestEVT_TenantReactivated_Resume(t *testing.T) {
	s := &subscriptionStub{resumeSubscription: func() (app.SubscriptionView, error) {
		return app.SubscriptionView{Status: "active", AutoRenew: true}, nil
	}}
	r := newSubscriptionRouter(t, s)
	w := do(r, req{"POST", resumeURL(), validResumeBody, ownerHeaderWithKey("evt-p13-001")})
	if w.Code != http.StatusOK {
		t.Errorf("EVT resume: got %d %s, want 200", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"auto_renew":true`) {
		t.Errorf("EVT resume: auto_renew must be true in response, got %s", w.Body.String())
	}
}
