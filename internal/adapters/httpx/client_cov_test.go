package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// SetObserver installs a dependency metric observer; calls made through the
// instrumented transport must invoke it once per request.
func TestSetObserverIsInvokedOnCall(t *testing.T) {
	var calls []string
	obs := Observer(func(dep, op, outcome string, _ time.Duration) {
		calls = append(calls, dep+":"+op+":"+outcome)
	})
	SetObserver(obs)
	t.Cleanup(func() { observer.Store(nil) })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if _, err := Call(context.Background(), New("depname", time.Second), http.MethodGet, srv.URL, "t1", "", nil); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("observer called %d times, want 1; got %v", len(calls), calls)
	}
	if calls[0] != "depname:list:success" {
		t.Errorf("observer args = %q, want \"depname:list:success\"", calls[0])
	}
}

// The instrumented transport reports outcome "error" on a 5xx response and
// "failure" on a 4xx response (used for the dependency metric label).
func TestRoundTripOutcomes(t *testing.T) {
	outcomes := map[int]string{
		http.StatusInternalServerError: "error",
		http.StatusBadRequest:          "failure",
	}
	for status, want := range outcomes {
		status, want := status, want
		t.Run(want, func(t *testing.T) {
			var got string
			obs := Observer(func(_, _, outcome string, _ time.Duration) { got = outcome })
			SetObserver(obs)
			t.Cleanup(func() { observer.Store(nil) })

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			defer srv.Close()

			if _, err := Call(context.Background(), New("dep", time.Second), http.MethodGet, srv.URL, "t1", "", nil); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("outcome = %q, want %q", got, want)
			}
		})
	}
}

// errStatus.Error is an unexported type; it surfaces through the instrumented
// transport when a 5xx dependency is called with the observer present.
// We exercise it indirectly by confirming the instrumented path records "error"
// for a 500 response (which calls gincommon.RecordSpanError with the errStatus).
func TestErrStatusPath(t *testing.T) {
	var got string
	obs := Observer(func(_, _, outcome string, _ time.Duration) { got = outcome })
	SetObserver(obs)
	t.Cleanup(func() { observer.Store(nil) })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	if _, err := Call(context.Background(), New("dep", time.Second), http.MethodGet, srv.URL, "t1", "", nil); err != nil {
		t.Fatal(err)
	}
	if got != "error" {
		t.Errorf("outcome for 503 = %q, want \"error\"", got)
	}
}

// errStatus.Error returns the HTTP status text for its integer value.
// It is an unexported type, so we test it directly within the package.
func TestErrStatusError(t *testing.T) {
	e := errStatus(503)
	got := e.Error()
	if got != "Service Unavailable" {
		t.Errorf("errStatus(503).Error() = %q, want %q", got, "Service Unavailable")
	}
	e2 := errStatus(500)
	if got2 := e2.Error(); got2 != "Internal Server Error" {
		t.Errorf("errStatus(500).Error() = %q, want %q", got2, "Internal Server Error")
	}
}

// Call sets Idempotency-Key when idemKey is non-empty.
func TestCallIdempotencyKey(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Idempotency-Key")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if _, err := Call(context.Background(), New("dep", time.Second), http.MethodPost, srv.URL, "t1", "idem-key-42", nil); err != nil {
		t.Fatal(err)
	}
	if got != "idem-key-42" {
		t.Errorf("Idempotency-Key = %q, want %q", got, "idem-key-42")
	}
}

// The instrumented transport reports outcome "error" when the underlying
// transport itself fails (e.g. connection refused).
func TestRoundTripTransportError(t *testing.T) {
	var got string
	obs := Observer(func(_, _, outcome string, _ time.Duration) { got = outcome })
	SetObserver(obs)
	t.Cleanup(func() { observer.Store(nil) })

	// Use a port that immediately refuses connections.
	_, err := Call(context.Background(), New("dep", time.Second), http.MethodGet, "http://127.0.0.1:1/x", "t1", "", nil)
	if err == nil {
		t.Fatal("expected transport error, got nil")
	}
	if got != "error" {
		t.Errorf("outcome on transport error = %q, want \"error\"", got)
	}
}

// Decode succeeds on a valid 2xx JSON body, populating the target struct.
func TestDecodeSuccess(t *testing.T) {
	type payload struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	want := payload{Name: "acme", Count: 42}
	b, _ := json.Marshal(want)
	r := Response{Status: http.StatusOK, Body: b}

	var got payload
	if err := r.Decode(&got); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got != want {
		t.Errorf("Decode = %+v, want %+v", got, want)
	}
}
