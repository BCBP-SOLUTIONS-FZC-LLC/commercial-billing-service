package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// BIL-API-4: a stored client_action carries the type only; the secret is added
// to the synchronous response of the caller that started the payment, and no
// read view ever returns one (not even a row an older build wrote).
func TestBIL_API_4_ClientSecretNeverStoredOrRead(t *testing.T) {
	stored := storedClientAction("3ds")
	if strings.Contains(string(stored), "client_secret") {
		t.Fatalf("stored action carries a secret: %s", stored)
	}

	legacy := []byte(`{"type":"3ds","client_secret":"pi_x_secret_y"}`)
	if ca := readClientAction(legacy); ca == nil || ca.Type != "3ds" || ca.ClientSecret != "" {
		t.Fatalf("legacy row read as %+v", ca)
	}
	if readClientAction(nil) != nil || readClientAction([]byte("not json")) != nil {
		t.Fatal("empty or malformed client_action must read as nil")
	}

	seat := seatView(domain.SeatPurchase{Status: domain.PurchaseRequiresAction, ClientAction: legacy})
	if seat.ClientAction == nil || seat.ClientAction.ClientSecret != "" {
		t.Fatalf("seat read view leaks the secret: %+v", seat.ClientAction)
	}
	addon := addonView(domain.QuotaAddonPurchase{Status: domain.PurchaseRequiresAction, ClientAction: legacy})
	if addon.ClientAction == nil || addon.ClientAction.ClientSecret != "" {
		t.Fatalf("add-on read view leaks the secret: %+v", addon.ClientAction)
	}

	// The synchronous response gets it, only for a 3-D Secure still awaiting action.
	got := seatView(domain.SeatPurchase{Status: domain.PurchaseRequiresAction, ClientAction: stored}).withSecret("pi_x_secret_y")
	if got.ClientAction == nil || got.ClientAction.ClientSecret != "pi_x_secret_y" {
		t.Fatalf("response lacks the secret: %+v", got.ClientAction)
	}
	if v := seatView(domain.SeatPurchase{Status: domain.PurchaseConfirmed}).withSecret("pi_x"); v.ClientAction != nil {
		t.Fatalf("a settled purchase must not gain an action: %+v", v.ClientAction)
	}
	session := addonView(domain.QuotaAddonPurchase{Status: domain.PurchaseRequiresAction, ClientAction: storedClientAction("payment_session")}).withSecret("pi_x")
	if session.ClientAction.ClientSecret != "" {
		t.Fatal("a hosted payment session never carries a client_secret")
	}
	if b, _ := json.Marshal(seatView(domain.SeatPurchase{Status: domain.PurchaseRequiresAction, ClientAction: stored})); strings.Contains(string(b), "client_secret") {
		t.Fatalf("a read of the stored row serialises a secret: %s", b)
	}
}
