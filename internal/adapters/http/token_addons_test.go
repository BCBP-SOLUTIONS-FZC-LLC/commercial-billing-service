// Scenario tests for the five token add-on endpoints:
//
//	GET  /api/v1/tenants/:id/token-packs                                 (B-P19)
//	POST /api/v1/tenants/:id/token-addons/purchases                      (B-P20)
//	GET  /api/v1/tenants/:id/token-addons/purchases/:purchase_id         (B-P21)
//	GET  /api/v1/tenants/:id/token-addons/purchases                      (B-P22)
//	POST /api/v1/tenants/:id/token-addons/purchases/:id/payment-session  (B-P23)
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

type tokenAddonStub struct {
	app.Unimplemented
	listTokenPacks      func() (app.TokenPackCatalog, error)
	purchaseTokenAddon  func() (app.PurchaseView, error)
	getAddonPurchase    func() (app.PurchaseView, error)
	listAddonPurchases  func() (app.List[app.PurchaseView], error)
	addonPaymentSession func() (app.HostedSession, error)
}

func (s *tokenAddonStub) ListTokenPacks(ctx context.Context, c app.Caller, id string) (app.TokenPackCatalog, error) {
	if s.listTokenPacks != nil {
		return s.listTokenPacks()
	}
	return s.Unimplemented.ListTokenPacks(ctx, c, id)
}
func (s *tokenAddonStub) PurchaseTokenAddon(ctx context.Context, c app.Caller, id string, r app.AddonPurchaseRequest) (app.PurchaseView, error) {
	if s.purchaseTokenAddon != nil {
		return s.purchaseTokenAddon()
	}
	return s.Unimplemented.PurchaseTokenAddon(ctx, c, id, r)
}
func (s *tokenAddonStub) GetAddonPurchase(ctx context.Context, c app.Caller, tenantID, purchaseID string) (app.PurchaseView, error) {
	if s.getAddonPurchase != nil {
		return s.getAddonPurchase()
	}
	return s.Unimplemented.GetAddonPurchase(ctx, c, tenantID, purchaseID)
}
func (s *tokenAddonStub) ListAddonPurchases(ctx context.Context, c app.Caller, id string, p app.Page) (app.List[app.PurchaseView], error) {
	if s.listAddonPurchases != nil {
		return s.listAddonPurchases()
	}
	return s.Unimplemented.ListAddonPurchases(ctx, c, id, p)
}
func (s *tokenAddonStub) AddonPaymentSession(ctx context.Context, c app.Caller, tenantID, purchaseID string) (app.HostedSession, error) {
	if s.addonPaymentSession != nil {
		return s.addonPaymentSession()
	}
	return s.Unimplemented.AddonPaymentSession(ctx, c, tenantID, purchaseID)
}

func newTokenAddonRouter(t *testing.T, s *tokenAddonStub) *Router {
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

func addonPurchasesURL() string      { return "/api/v1/tenants/" + tenantA + "/token-addons/purchases" }
func addonPurchaseURL() string       { return addonPurchasesURL() + "/" + someID }
func addonPaymentSessionURL() string { return addonPurchaseURL() + "/payment-session" }

const validAddonBody = `{"pack_code":"tokens_5m","pack_quantity":1,"accept_terms":true}`

// ═══════════════════════════════════════════════════════════════════════════════
// B-P19: GET /token-packs
// ═══════════════════════════════════════════════════════════════════════════════

// Collection paused — tenant sees eligible=false reason=collection_paused.
func TestListTokenPacks_CollectionPaused(t *testing.T) {
	s := &tokenAddonStub{listTokenPacks: func() (app.TokenPackCatalog, error) {
		reason := "collection_paused"
		return app.TokenPackCatalog{Eligible: false, IneligibleReason: &reason}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("collection paused: got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "collection_paused") {
		t.Errorf("response must contain ineligible_reason=collection_paused, got %s", w.Body.String())
	}
}

// Entitlements unavailable — eligible=false reason=not_available (fail closed).
func TestListTokenPacks_EntitlementsUnavailable(t *testing.T) {
	s := &tokenAddonStub{listTokenPacks: func() (app.TokenPackCatalog, error) {
		reason := "not_available"
		return app.TokenPackCatalog{Eligible: false, IneligibleReason: &reason}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("entitlements down: got %d, want 200 (fail closed)", w.Code)
	}
}

// DB unavailable during token pack list.
func TestListTokenPacks_DBUnavailable(t *testing.T) {
	s := &tokenAddonStub{listTokenPacks: func() (app.TokenPackCatalog, error) {
		return app.TokenPackCatalog{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member role lacks billing.view → 403.
func TestListTokenPacks_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P20: POST /token-addons/purchases
// ═══════════════════════════════════════════════════════════════════════════════

// accept_terms=false — service layer rejects → 422 TERMS_NOT_ACCEPTED.
// (HTTP binding allows false; service enforces the terms acceptance rule.)
func TestPurchaseTokenAddon_TermsNotAccepted(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrTermsNotAccepted, "accept_terms must be true")
	}}
	r := newTokenAddonRouter(t, s)
	body := `{"pack_code":"tokens_5m","pack_quantity":1,"accept_terms":false}`
	w := do(r, req{"POST", addonPurchasesURL(), body, ownerHeaderWithKey("addon-terms-001")})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "TERMS_NOT_ACCEPTED" {
		t.Errorf("terms: got %d %s, want 422 TERMS_NOT_ACCEPTED", w.Code, errorCode(w))
	}
}

// Pack code not active for account currency → 409 ADDON_NOT_AVAILABLE.
func TestPurchaseTokenAddon_PackNotAvailable(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonNotAvailable, "no active pack for this currency")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-nopack-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_NOT_AVAILABLE" {
		t.Errorf("not available: got %d %s, want 409 ADDON_NOT_AVAILABLE", w.Code, errorCode(w))
	}
}

// Collection paused → 409 COLLECTION_PAUSED.
func TestPurchaseTokenAddon_CollectionPaused(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrCollectionPaused, "billing is paused")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-paused-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "COLLECTION_PAUSED" {
		t.Errorf("paused: got %d %s, want 409 COLLECTION_PAUSED", w.Code, errorCode(w))
	}
}

// Owner-only restriction on trial tenant → 409 ADDON_NOT_ELIGIBLE (owner_only).
func TestPurchaseTokenAddon_OwnerOnlyForTrial(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonNotEligible, "owner only").
			With("ineligible_reason", "owner_only")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-owner-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_NOT_ELIGIBLE" {
		t.Errorf("owner only: got %d %s, want 409 ADDON_NOT_ELIGIBLE", w.Code, errorCode(w))
	}
}

// Monthly cap reached → 409 ADDON_CAP_REACHED (cap_remaining_tokens).
func TestPurchaseTokenAddon_MonthlyCap(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonCapReached, "monthly cap exceeded").
			With("cap_remaining_tokens", int64(0))
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-monthly-cap-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_CAP_REACHED" {
		t.Errorf("monthly cap: got %d %s, want 409 ADDON_CAP_REACHED", w.Code, errorCode(w))
	}
}

// Provider not certified → 503 PROVIDER_NOT_ENABLED (new trial account).
func TestPurchaseTokenAddon_ProviderNotEnabled(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrProviderNotEnabled, "provider has no valid certification")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-nocert-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_NOT_ENABLED" {
		t.Errorf("not certified: got %d %s, want 503 PROVIDER_NOT_ENABLED", w.Code, errorCode(w))
	}
}

// Entitlements unavailable during fresh purchase check → 503.
func TestPurchaseTokenAddon_EntitlementsUnavailable(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrEntitlementsUnavailable, "entitlements is down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-ent-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "ENTITLEMENTS_UNAVAILABLE" {
		t.Errorf("entitlements down: got %d %s, want 503 ENTITLEMENTS_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Provider unavailable during ChargeOneOff → 503.
func TestPurchaseTokenAddon_ProviderUnavailable(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Idempotency replay — 202 replays as 202.
func TestPurchaseTokenAddon_IdempotentReplay(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Kind: "token_addon", Status: "confirmed"}, nil
	}}
	r := newTokenAddonRouter(t, s)
	h := ownerHeaderWithKey("addon-replay-001")
	first := do(r, req{"POST", addonPurchasesURL(), validAddonBody, h})
	second := do(r, req{"POST", addonPurchasesURL(), validAddonBody, h})
	if first.Code != http.StatusAccepted || second.Code != http.StatusAccepted ||
		second.Header().Get(headerReplayed) != "true" {
		t.Errorf("replay: first=%d second=%d replayed=%q, want 202/202/true",
			first.Code, second.Code, second.Header().Get(headerReplayed))
	}
}

// Same key different body → 422 IDEMPOTENCY_KEY_REUSED.
func TestPurchaseTokenAddon_IdempotencyKeyReused(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Kind: "token_addon", Status: "confirmed"}, nil
	}}
	r := newTokenAddonRouter(t, s)
	h := ownerHeaderWithKey("addon-reuse-001")
	_ = do(r, req{"POST", addonPurchasesURL(), validAddonBody, h})
	diff := `{"pack_code":"tokens_1m","pack_quantity":1,"accept_terms":true}`
	w := do(r, req{"POST", addonPurchasesURL(), diff, h})
	if w.Code != http.StatusUnprocessableEntity || errorCode(w) != "IDEMPOTENCY_KEY_REUSED" {
		t.Errorf("reuse: got %d %s, want 422 IDEMPOTENCY_KEY_REUSED", w.Code, errorCode(w))
	}
}

// DB unavailable during token purchase.
func TestPurchaseTokenAddon_DBUnavailable(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("addon-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P21: GET /token-addons/purchases/:purchase_id
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during get addon purchase.
func TestGetAddonPurchase_DBUnavailable(t *testing.T) {
	s := &tokenAddonStub{getAddonPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", addonPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// member role → 403 INSUFFICIENT_PERMISSION.
func TestGetAddonPurchase_MemberForbidden(t *testing.T) {
	r, _, _ := newAPI(t, true)
	w := do(r, req{"GET", addonPurchaseURL(), "", identity(tenantA, domain.RoleMember)})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_PERMISSION" {
		t.Errorf("member: got %d %s, want 403 INSUFFICIENT_PERMISSION", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P22: GET /token-addons/purchases
// ═══════════════════════════════════════════════════════════════════════════════

// DB unavailable during list addon purchases.
func TestListAddonPurchases_DBUnavailable(t *testing.T) {
	s := &tokenAddonStub{listAddonPurchases: func() (app.List[app.PurchaseView], error) {
		return app.List[app.PurchaseView]{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", addonPurchasesURL(), "", ownerHeader()})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P23: POST /token-addons/purchases/:id/payment-session
// ═══════════════════════════════════════════════════════════════════════════════

// Provider unavailable during payment session creation.
func TestAddonPaymentSession_ProviderUnavailable(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrProviderUnavailable, "stripe is down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("addon-pay-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// DB unavailable during payment session.
func TestAddonPaymentSession_DBUnavailable(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("addon-pay-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P19: GET /token-packs — additional happy paths
// ═══════════════════════════════════════════════════════════════════════════════

// Paid tenant sees eligible packs → 200 eligible=true.
func TestB_P19_Eligible_200(t *testing.T) {
	s := &tokenAddonStub{listTokenPacks: func() (app.TokenPackCatalog, error) {
		return app.TokenPackCatalog{
			Eligible: true,
			Items:    []app.TokenPackView{{PackCode: "tokens_100k"}},
		}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("eligible packs: got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "tokens_100k") {
		t.Errorf("response must contain pack_code tokens_100k, got %s", w.Body.String())
	}
}

// Trial tenant sees eligible=false reason=trial → 200.
func TestB_P19_Trial_Ineligible(t *testing.T) {
	reason := "trial"
	s := &tokenAddonStub{listTokenPacks: func() (app.TokenPackCatalog, error) {
		return app.TokenPackCatalog{Eligible: false, IneligibleReason: &reason}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("trial ineligible: got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "trial") {
		t.Errorf("response must contain ineligible_reason=trial, got %s", w.Body.String())
	}
}

// Unlimited plan sees eligible=false reason=unlimited → 200.
func TestB_P19_Unlimited_Ineligible(t *testing.T) {
	reason := "unlimited"
	s := &tokenAddonStub{listTokenPacks: func() (app.TokenPackCatalog, error) {
		return app.TokenPackCatalog{Eligible: false, IneligibleReason: &reason}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", "/api/v1/tenants/" + tenantA + "/token-packs", "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("unlimited ineligible: got %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "unlimited") {
		t.Errorf("response must contain ineligible_reason=unlimited, got %s", w.Body.String())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P20: POST /token-addons/purchases — additional cases
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: stub returns pending purchase → 202.
func TestB_P20_Purchase_202(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Status: "pending"}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-happy-001")})
	if w.Code != http.StatusAccepted {
		t.Errorf("purchase 202: got %d, want 202", w.Code)
	}
}

// 3-D Secure action required → 402 PAYMENT_ACTION_REQUIRED.
func TestB_P20_3DS_202(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPaymentActionRequired, "3DS")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-3ds-001")})
	if w.Code != http.StatusPaymentRequired || errorCode(w) != "PAYMENT_ACTION_REQUIRED" {
		t.Errorf("3DS: got %d %s, want 402 PAYMENT_ACTION_REQUIRED", w.Code, errorCode(w))
	}
}

// Trial cap reached → 409 ADDON_CAP_REACHED.
func TestB_P20_TrialCapReached_422(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonCapReached, "trial cap reached")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-trialcap-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_CAP_REACHED" {
		t.Errorf("trial cap: got %d %s, want 409 ADDON_CAP_REACHED", w.Code, errorCode(w))
	}
}

// Addon not eligible → 409 ADDON_NOT_ELIGIBLE.
func TestB_P20_NotEligible_422(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonNotEligible, "not eligible")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-noteligible-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_NOT_ELIGIBLE" {
		t.Errorf("not eligible: got %d %s, want 409 ADDON_NOT_ELIGIBLE", w.Code, errorCode(w))
	}
}

// No active subscription → 409 SUBSCRIPTION_REQUIRED.
func TestB_P20_NoSub_422(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrSubscriptionRequired, "no active subscription")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-nosub-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "SUBSCRIPTION_REQUIRED" {
		t.Errorf("no sub: got %d %s, want 409 SUBSCRIPTION_REQUIRED", w.Code, errorCode(w))
	}
}

// Monthly cap reached → 409 ADDON_CAP_REACHED.
func TestBuyTokenAddon_MonthlyCapReached_409(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrAddonCapReached, "monthly cap")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-monthlycap-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "ADDON_CAP_REACHED" {
		t.Errorf("monthly cap: got %d %s, want 409 ADDON_CAP_REACHED", w.Code, errorCode(w))
	}
}

// Trial owner-only restriction → 403 INSUFFICIENT_ROLE.
func TestBuyTokenAddon_TrialOwnerOnlyRestriction_409(t *testing.T) {
	s := &tokenAddonStub{purchaseTokenAddon: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrInsufficientRole, "trial owner only")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPurchasesURL(), validAddonBody, ownerHeaderWithKey("bp20-owneronly-001")})
	if w.Code != http.StatusForbidden || errorCode(w) != "INSUFFICIENT_ROLE" {
		t.Errorf("trial owner only: got %d %s, want 403 INSUFFICIENT_ROLE", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P21: GET /token-addons/purchases/:purchase_id — additional cases
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: stub returns confirmed purchase → 200.
func TestB_P21_GetPurchase_200(t *testing.T) {
	s := &tokenAddonStub{getAddonPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{PurchaseID: someID, Status: "confirmed"}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", addonPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("get purchase: got %d, want 200", w.Code)
	}
}

// Purchase not found → 404 PURCHASE_NOT_FOUND.
func TestB_P21_NotFound_404(t *testing.T) {
	s := &tokenAddonStub{getAddonPurchase: func() (app.PurchaseView, error) {
		return app.PurchaseView{}, domain.NewError(domain.ErrPurchaseNotFound, "not found")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", addonPurchaseURL(), "", ownerHeader()})
	if w.Code != http.StatusNotFound || errorCode(w) != "PURCHASE_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 PURCHASE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P22: GET /token-addons/purchases — additional cases
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: returns list with one item → 200.
func TestB_P22_List_200(t *testing.T) {
	s := &tokenAddonStub{listAddonPurchases: func() (app.List[app.PurchaseView], error) {
		return app.List[app.PurchaseView]{Items: []app.PurchaseView{{PurchaseID: someID}}}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", addonPurchasesURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("list 200: got %d, want 200", w.Code)
	}
}

// Empty list → 200 with empty items.
func TestB_P22_Empty_200(t *testing.T) {
	s := &tokenAddonStub{listAddonPurchases: func() (app.List[app.PurchaseView], error) {
		return app.List[app.PurchaseView]{Items: []app.PurchaseView{}}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"GET", addonPurchasesURL(), "", ownerHeader()})
	if w.Code != http.StatusOK {
		t.Errorf("empty list: got %d, want 200", w.Code)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// B-P23: POST /token-addons/purchases/:id/payment-session — additional cases
// ═══════════════════════════════════════════════════════════════════════════════

// Happy path: stub returns hosted session URL → 201.
func TestB_P23_PaymentSession_201(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{URL: "https://pay.stripe.com/xxx"}, nil
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("bp23-happy-001")})
	if w.Code != http.StatusCreated {
		t.Errorf("payment session: got %d, want 201", w.Code)
	}
}

// Purchase already confirmed → 409 PURCHASE_NOT_AWAITING_PAYMENT.
func TestB_P23_AlreadyConfirmed_409(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrPurchaseNotAwaitingPayment, "already confirmed")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("bp23-confirmed-001")})
	if w.Code != http.StatusConflict || errorCode(w) != "PURCHASE_NOT_AWAITING_PAYMENT" {
		t.Errorf("already confirmed: got %d %s, want 409 PURCHASE_NOT_AWAITING_PAYMENT", w.Code, errorCode(w))
	}
}

// Purchase not found → 404 PURCHASE_NOT_FOUND.
func TestB_P23_NotFound_404(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrPurchaseNotFound, "not found")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("bp23-notfound-001")})
	if w.Code != http.StatusNotFound || errorCode(w) != "PURCHASE_NOT_FOUND" {
		t.Errorf("not found: got %d %s, want 404 PURCHASE_NOT_FOUND", w.Code, errorCode(w))
	}
}

// DB unavailable during addon payment session creation.
func TestCreateAddonPaymentSession_DbUnavailable_503(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrDBUnavailable, "pool down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("bp23-db-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "DB_UNAVAILABLE" {
		t.Errorf("DB down: got %d %s, want 503 DB_UNAVAILABLE", w.Code, errorCode(w))
	}
}

// Provider unavailable during addon payment session creation.
func TestCreateAddonPaymentSession_ProviderUnavailable_503(t *testing.T) {
	s := &tokenAddonStub{addonPaymentSession: func() (app.HostedSession, error) {
		return app.HostedSession{}, domain.NewError(domain.ErrProviderUnavailable, "stripe down")
	}}
	r := newTokenAddonRouter(t, s)
	w := do(r, req{"POST", addonPaymentSessionURL(), "{}", ownerHeaderWithKey("bp23-prov-001")})
	if w.Code != http.StatusServiceUnavailable || errorCode(w) != "PROVIDER_UNAVAILABLE" {
		t.Errorf("provider down: got %d %s, want 503 PROVIDER_UNAVAILABLE", w.Code, errorCode(w))
	}
}
