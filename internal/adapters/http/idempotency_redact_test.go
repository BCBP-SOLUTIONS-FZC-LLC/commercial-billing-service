package http

import (
	"strings"
	"testing"
)

// TestIsRetryableConflict_NonRetryable covers the false-return path: a 409
// with a non-retryable code (e.g. PLAN_CHANGE_BLOCKED) must not be retried.
func TestIsRetryableConflict_NonRetryable(t *testing.T) {
	body := []byte(`{"status":409,"code":"PLAN_CHANGE_BLOCKED","title":"Blocked"}`)
	if isRetryableConflict(body) {
		t.Error("PLAN_CHANGE_BLOCKED must not be retryable")
	}
}

// TestIsRetryableConflict_InvalidBody covers the error-decode path: malformed
// JSON returns false.
func TestIsRetryableConflict_InvalidBody(t *testing.T) {
	if isRetryableConflict([]byte("not json")) {
		t.Error("malformed body must not be retryable")
	}
}

// BIL-API-4: the idempotency record stores and replays a response body, so a
// client_secret is removed (at any depth) before it is stored.
func TestBIL_API_4_IdempotencyBodyRedactsClientSecret(t *testing.T) {
	body := []byte(`{"purchase_id":"p1","status":"requires_action","client_action":{"type":"3ds","client_secret":"pi_1_secret_2"},"items":[{"action":{"client_secret":"pi_3_secret_4","type":"3ds"}}]}`)
	got := string(redactClientSecret(body))
	if strings.Contains(got, "client_secret") || strings.Contains(got, "secret_") {
		t.Fatalf("secret survived redaction: %s", got)
	}
	for _, want := range []string{`"purchase_id":"p1"`, `"type":"3ds"`, `"status":"requires_action"`} {
		if !strings.Contains(got, want) {
			t.Errorf("redaction dropped %s: %s", want, got)
		}
	}
	plain := []byte(`{"status":"confirmed"}`)
	if string(redactClientSecret(plain)) != string(plain) {
		t.Error("a body without the key must be returned unchanged")
	}
	if got := redactClientSecret(nil); got != nil {
		t.Errorf("nil body: %v", got)
	}
	bad := []byte(`{"client_secret": broken`)
	if string(redactClientSecret(bad)) != string(bad) {
		t.Error("an unparsable body is returned unchanged")
	}
}
