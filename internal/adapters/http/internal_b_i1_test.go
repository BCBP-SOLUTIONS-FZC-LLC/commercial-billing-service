// Scenario tests for the internal BFF signup endpoint:
//
//	POST /api/v1/internal/subscriptions/authorize-and-charge (B-I1)
package http

import (
	"net/http"
	"strings"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// Fixed body for B-I1 tests.
const internalChargeBody = `{"tenant_id":"` + tenantA + `","plan_code":"pro","licensed_seats":10,"payment_method_ref":"pm_1ABC"}`

// Valid B-I1 idempotency key format: "charge:<tenant_id>"
func bffKey() map[string]string {
	h := map[string]string{
		"x-tenant-id":        tenantA,
		headerXFCC:           bffXFCC,
		headerIdempotencyKey: "charge:" + tenantA,
	}
	return h
}

func internalPath() string {
	return "/api/v1/internal/subscriptions/authorize-and-charge"
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-I1 — payment outcome scenarios
// ═══════════════════════════════════════════════════════════════════════════════

// 3DS required during initial charge → 402 PAYMENT_ACTION_REQUIRED with action object.
func TestInternalCharge_3DSRequired(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	calls := 0
	rec.charge = func() (app.ChargeResult, error) {
		calls++
		return app.ChargeResult{}, domain.NewError(domain.ErrPaymentActionRequired, "3DS required").
			With("action", map[string]string{"type": "3ds", "client_secret": "pi_secret_xxx"}).
			With("billing_subscription_id", someID)
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_ACTION_REQUIRED" {
		t.Errorf("3DS: got %d %s, want 402 PAYMENT_ACTION_REQUIRED", w.Code, errorCode(w))
	}
	if !strings.Contains(w.Body.String(), "client_secret") {
		t.Errorf("response must contain client_secret in action, got %s", w.Body.String())
	}
	if calls != 1 {
		t.Errorf("charge called %d times, want 1", calls)
	}
}

// 3DS window expired → 410 CHARGE_EXPIRED.
func TestInternalCharge_3DSExpired(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrChargeExpired, "3DS window expired")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusGone || errorCode(w) != "CHARGE_EXPIRED" {
		t.Errorf("expired: got %d %s, want 410 CHARGE_EXPIRED", w.Code, errorCode(w))
	}
}

// First call still in-flight → 409 REQUEST_IN_PROGRESS with Retry-After.
func TestInternalCharge_RequestInProgress(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrRequestInProgress, "first call still running")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusConflict || errorCode(w) != "REQUEST_IN_PROGRESS" {
		t.Errorf("in progress: got %d %s, want 409 REQUEST_IN_PROGRESS", w.Code, errorCode(w))
	}
}

// Manual provider cannot charge off-session → 409 PROVIDER_OPERATION_UNSUPPORTED.
func TestInternalCharge_ProviderOperationUnsupported(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrProviderOperationUnsupported, "manual provider cannot charge off-session")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusConflict || errorCode(w) != "PROVIDER_OPERATION_UNSUPPORTED" {
		t.Errorf("unsupported: got %d %s, want 409 PROVIDER_OPERATION_UNSUPPORTED", w.Code, errorCode(w))
	}
}

// Billing account exists in different currency → 422 CURRENCY_MISMATCH.
func TestInternalCharge_CurrencyMismatch(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrCurrencyMismatch, "account currency differs")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "CURRENCY_MISMATCH" {
		t.Errorf("currency: got %d %s, want 422 CURRENCY_MISMATCH", w.Code, errorCode(w))
	}
}

// No price for plan/interval/currency → 422 PRICE_NOT_AVAILABLE.
func TestInternalCharge_PriceNotAvailable(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrPriceNotAvailable, "no price for this plan and currency")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "PRICE_NOT_AVAILABLE" {
		t.Errorf("price: got %d %s, want 422 PRICE_NOT_AVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during charge.
func TestInternalCharge_DBUnavailable(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Provider not certified → 503 PROVIDER_NOT_ENABLED.
func TestInternalCharge_ProviderNotEnabled(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrProviderNotEnabled, "provider has no valid certification")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_NOT_ENABLED" {
		t.Errorf("not certified: got %d %s, want 503 PROVIDER_NOT_ENABLED", w.Code, errorCode(w))
	}
}

// IAM unavailable during charge (e.g. I-11 for seat check).
func TestInternalCharge_IAMUnavailable(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrIAMUnavailable, "IAM is down")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "IAM_UNAVAILABLE" {
		t.Errorf("IAM down: got %d %s, want 503 IAM_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Idempotency replay after successful charge — same key/body → 200 replayed.
// (B-I1 uses KeepInFlight for 402 so a retry re-runs; for 201 it replays.)
func TestInternalCharge_IdempotentReplay(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	calls := 0
	rec.charge = func() (app.ChargeResult, error) {
		calls++
		return app.ChargeResult{BillingSubscriptionID: someID, Status: "active", Provider: "stripe"}, nil
	}
	h := bffKey()
	first := do(r, req{"POST", internalPath(), internalChargeBody, h})
	second := do(r, req{"POST", internalPath(), internalChargeBody, h})
	// 201 → 200 on replay (§5.5)
	if first.Code != http.StatusCreated || second.Code != http.StatusOK ||
		second.Header().Get(headerReplayed) != "true" || calls != 1 {
		t.Errorf("replay: first=%d second=%d replayed=%q calls=%d, want 201/200/true/1",
			first.Code, second.Code, second.Header().Get(headerReplayed), calls)
	}
}

// Payment declined with decline_reason extension field.
func TestInternalCharge_PaymentDeclinedWithReason(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrPaymentDeclined, "card declined").
			With("decline_reason", "insufficient_funds")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_DECLINED" {
		t.Errorf("declined: got %d %s, want 402 PAYMENT_DECLINED", w.Code, errorCode(w))
	}
	if !strings.Contains(w.Body.String(), "decline_reason") {
		t.Errorf("response must contain decline_reason extension, got %s", w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-I1 — Excel test sheet aliases (exact names required by the test plan)
// ═══════════════════════════════════════════════════════════════════════════════

// TestAuthorizeAndCharge_CurrencyMismatch_422 — billing account exists in a
// different currency → 422 CURRENCY_MISMATCH.
func TestAuthorizeAndCharge_CurrencyMismatch_422(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrCurrencyMismatch, "account currency differs")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "CURRENCY_MISMATCH" {
		t.Errorf("currency: got %d %s, want 422 CURRENCY_MISMATCH", w.Code, errorCode(w))
	}
}

// TestAuthorizeAndCharge_NoPriceForPlan_422 — no price configured for plan /
// interval / currency → 422 PRICE_NOT_AVAILABLE.
func TestAuthorizeAndCharge_NoPriceForPlan_422(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrPriceNotAvailable, "no price for this plan and currency")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "PRICE_NOT_AVAILABLE" {
		t.Errorf("price: got %d %s, want 422 PRICE_NOT_AVAILABLE", w.Code, errorCode(w))
	}
}

// TestAuthorizeAndCharge_IdempotencyReplay_200 — same idempotency key on a
// completed 201 replays as 200 with Idempotency-Replayed: true (§5.5).
func TestAuthorizeAndCharge_IdempotencyReplay_200(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	calls := 0
	rec.charge = func() (app.ChargeResult, error) {
		calls++
		return app.ChargeResult{BillingSubscriptionID: someID, Status: "active", Provider: "stripe"}, nil
	}
	h := bffKey()
	first := do(r, req{"POST", internalPath(), internalChargeBody, h})
	second := do(r, req{"POST", internalPath(), internalChargeBody, h})
	if first.Code != http.StatusCreated || second.Code != http.StatusOK ||
		second.Header().Get(headerReplayed) != "true" || calls != 1 {
		t.Errorf("replay: first=%d second=%d replayed=%q calls=%d, want 201/200/true/1",
			first.Code, second.Code, second.Header().Get(headerReplayed), calls)
	}
}

// TestAuthorizeAndCharge_PaymentDeclinedWithReason_402 — card declined with
// a decline_reason extension field → 402 PAYMENT_DECLINED.
func TestAuthorizeAndCharge_PaymentDeclinedWithReason_402(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrPaymentDeclined, "card declined").
			With("decline_reason", "insufficient_funds")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_DECLINED" {
		t.Errorf("declined: got %d %s, want 402 PAYMENT_DECLINED", w.Code, errorCode(w))
	}
	if !strings.Contains(w.Body.String(), "decline_reason") {
		t.Errorf("response must contain decline_reason extension, got %s", w.Body.String())
	}
}

// TestB_I1_ManualImmediate — direct signup with the manual provider returns
// 201 with status "active" immediately (no 3DS action required).
func TestB_I1_ManualImmediate(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{BillingSubscriptionID: someID, Status: "active", Provider: "manual"}, nil
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusCreated {
		t.Errorf("manual immediate: got %d, want 201", w.Code)
	}
}

// TestB_I1_AlreadyExists_409 — a non-ended subscription already exists for
// the tenant → 409 SUBSCRIPTION_ALREADY_EXISTS (BIL-SUB-3).
func TestB_I1_AlreadyExists_409(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrSubscriptionAlreadyExists, "subscription exists")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_ALREADY_EXISTS" {
		t.Errorf("already exists: got %d %s, want 409 SUBSCRIPTION_ALREADY_EXISTS", w.Code, errorCode(w))
	}
}

// TestB_I1_ProviderDown_503 — provider has no valid certification →
// 503 PROVIDER_NOT_ENABLED (BIL-PROV-1).
func TestB_I1_ProviderDown_503(t *testing.T) {
	r, rec, _ := newAPI(t, true)
	rec.charge = func() (app.ChargeResult, error) {
		return app.ChargeResult{}, domain.NewError(domain.ErrProviderNotEnabled, "provider has no valid certification")
	}
	w := do(r, req{"POST", internalPath(), internalChargeBody, bffKey()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_NOT_ENABLED" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_NOT_ENABLED", w.Code, errorCode(w))
	}
}
