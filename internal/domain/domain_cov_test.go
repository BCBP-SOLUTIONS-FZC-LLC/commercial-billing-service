package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
)

func TestDomainErrorWithCause(t *testing.T) {
	e := &DomainError{Code: ErrValidation, Message: "bad", Cause: errors.New("root")}
	if got := e.Error(); got != "VALIDATION_ERROR: bad: root" {
		t.Errorf("Error() = %q", got)
	}
}

func TestProblemTypeAndInternalProblem(t *testing.T) {
	if _, ok := ProblemType(ErrValidation); !ok {
		t.Error("VALIDATION_ERROR has no problem type")
	}
	if _, ok := ProblemType("NO_SUCH_CODE"); ok {
		t.Error("unknown code has a problem type")
	}
	for _, code := range []ErrorCode{ErrInternal, "NO_SUCH_CODE"} {
		p := (&DomainError{Code: code, Message: "secret detail"}).Problem()
		if p.Status() != 500 || p.Code != string(ErrInternal) {
			t.Errorf("%s: problem %d %s, want 500 INTERNAL", code, p.Status(), p.Code)
		}
	}
}

func TestIntervalValidAndCurrencyExponent(t *testing.T) {
	if !IntervalYear.Valid() || BillingInterval("week").Valid() {
		t.Error("interval validity wrong")
	}
	if _, err := MinorUnitExponent("us"); err == nil {
		t.Error("malformed currency accepted")
	}
}

func TestSeatsReasonForUnknownBuilder(t *testing.T) {
	if r, ok := SeatsReasonFor(BuilderSeatsResync); !ok || r != SeatsResync {
		t.Errorf("resync → %q %v", r, ok)
	}
	if _, ok := SeatsReasonFor("nope"); ok {
		t.Error("unknown builder mapped")
	}
}

func TestCanSagaTransitionOrStayUnknownState(t *testing.T) {
	if CanSagaTransitionOrStay(ConversionSaga{State: "bogus"}) {
		t.Error("unknown state may stay")
	}
	if !CanSagaTransitionOrStay(ConversionSaga{State: SagaConfirmed}) {
		t.Error("confirmed may stay")
	}
}

func TestCheckoutProviderCreatedAndBackoff(t *testing.T) {
	if (CheckoutSession{ProviderSessionID: PendingSessionPrefix + "x"}).ProviderCreated() {
		t.Error("pending session reported created")
	}
	if !(CheckoutSession{ProviderSessionID: "cs_1"}).ProviderCreated() {
		t.Error("provider session reported pending")
	}
	if got := SagaBackoff(3, time.Minute); got != 8*time.Second {
		t.Errorf("backoff(3) = %s", got)
	}
	if got := SagaBackoff(20, time.Minute); got != time.Minute {
		t.Errorf("backoff(20) = %s", got)
	}
}

func TestCertOutcome(t *testing.T) {
	if _, _, known := CertOutcome("cert-9.9", "native", "native", nil); known {
		t.Error("unknown suite known")
	}
	missing, ok, known := CertOutcome("cert-1.0", "fallback", "fallback",
		[]CertResult{{Capability: "proration", Case: "calculator_charged", Passed: true}})
	if !known || !ok || len(missing) == 0 {
		t.Errorf("fallback: missing %d ok %v known %v", len(missing), ok, known)
	}
	if _, ok, _ := CertOutcome("cert-1.0", "fallback", "native", nil); ok {
		t.Error("declared native proved by fallback")
	}
}

func TestPaymentEventKinds(t *testing.T) {
	if KindIgnored.ChangesState() || !KindInvoicePaid.ChangesState() {
		t.Error("ChangesState wrong")
	}
	for k, want := range map[NormalisedKind]ProviderObjectKind{
		KindSubscriptionUpdated: ObjectSubscription, KindSubscriptionEnded: ObjectSubscription,
		KindScheduleUpdated: ObjectSchedule, KindRefundUpdated: ObjectRefund,
		KindDisputeOpened: ObjectDispute, KindDisputeClosed: ObjectDispute,
		KindFraudWarning: ObjectEarlyFraudWarning, KindCustomerUpdated: ObjectCustomer,
		KindCheckoutExpired: ObjectCheckoutSession, KindIgnored: "",
	} {
		if got := ObjectKindFor(k); got != want {
			t.Errorf("%s → %q, want %q", k, got, want)
		}
	}
	if got := (ProviderObjectRef{Kind: ObjectInvoice, ID: "in_1"}).String(); got != "in_1" {
		t.Errorf("String() = %q", got)
	}
}

func wantInvalid(t *testing.T, name string, err error, fragment string) {
	t.Helper()
	if !errors.Is(err, ErrInvalidPayload) || !strings.Contains(err.Error(), fragment) {
		t.Errorf("%s: err %v, want invalid payload containing %q", name, err, fragment)
	}
}

// ---------------------------------------------------------------------------
// New coverage tests (appended)
// ---------------------------------------------------------------------------

// TestDomainErrorNoCause covers the else branch of Error() (no cause).
func TestDomainErrorNoCause(t *testing.T) {
	e := &DomainError{Code: ErrValidation, Message: "bad input"}
	want := "VALIDATION_ERROR: bad input"
	if got := e.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestDomainErrorProblemNonInternal covers the problem.NewError branch of
// Problem() (a known, non-internal error code).
func TestDomainErrorProblemNonInternal(t *testing.T) {
	e := &DomainError{Code: ErrValidation, Message: "bad"}
	p := e.Problem()
	if p == nil {
		t.Fatal("Problem() returned nil")
	}
	if p.Status() != 400 {
		t.Errorf("Problem().Status() = %d, want 400", p.Status())
	}
}

// TestDomainErrorAs covers both branches of DomainError.As:
// the true path (target is **problem.Error) and the false path (wrong type).
func TestDomainErrorAs(t *testing.T) {
	de := &DomainError{Code: ErrValidation, Message: "as test"}

	// true branch: errors.As uses As to populate a *problem.Error.
	var pe *problem.Error
	if !errors.As(de, &pe) {
		t.Error("errors.As(DomainError, **problem.Error) should return true")
	}
	if pe == nil || pe.Status() != 400 {
		t.Errorf("populated problem.Error has status %d, want 400", pe.Status())
	}

	// false branch: wrong target type → As returns false.
	if de.As(nil) {
		t.Error("As(nil) should return false")
	}
}

// TestSeatsReasonForAfterConversion covers the BuilderSeatsAfterConversion branch.
func TestSeatsReasonForAfterConversion(t *testing.T) {
	r, ok := SeatsReasonFor(BuilderSeatsAfterConversion)
	if !ok || r != SeatsConversion {
		t.Errorf("BuilderSeatsAfterConversion → %q %v, want %q true", r, ok, SeatsConversion)
	}
}

// TestMoneyIsZero covers Money.IsZero.
func TestMoneyIsZero(t *testing.T) {
	if !(Money{AmountMinor: 0, Currency: "USD"}).IsZero() {
		t.Error("zero amount should be IsZero()")
	}
	if (Money{AmountMinor: 1, Currency: "USD"}).IsZero() {
		t.Error("non-zero amount should not be IsZero()")
	}
}

// TestPurchaseStatusOpen covers PurchaseStatus.Open.
func TestPurchaseStatusOpen(t *testing.T) {
	for _, s := range []PurchaseStatus{PurchasePendingPayment, PurchaseRequiresAction} {
		if !s.Open() {
			t.Errorf("PurchaseStatus %q should be Open", s)
		}
	}
	for _, s := range []PurchaseStatus{PurchaseConfirmed, PurchaseFailed, PurchaseExpired, PurchaseCancelled} {
		if s.Open() {
			t.Errorf("PurchaseStatus %q should not be Open", s)
		}
	}
}

// TestScheduleStatusOpen covers ScheduleStatus.Open.
func TestScheduleStatusOpen(t *testing.T) {
	for _, s := range []ScheduleStatus{ScheduleScheduled, ScheduleApplying} {
		if !s.Open() {
			t.Errorf("ScheduleStatus %q should be Open", s)
		}
	}
	for _, s := range []ScheduleStatus{ScheduleApplied, ScheduleSkipped, ScheduleCancelled} {
		if s.Open() {
			t.Errorf("ScheduleStatus %q should not be Open", s)
		}
	}
}

// TestCertificationStatusEnables covers CertificationStatus.Enables.
func TestCertificationStatusEnables(t *testing.T) {
	for _, s := range []CertificationStatus{CertPassed, CertExempt} {
		if !s.Enables() {
			t.Errorf("CertificationStatus %q should Enables()", s)
		}
	}
	for _, s := range []CertificationStatus{CertPendingReview, CertFailed, CertRejected, CertRevoked} {
		if s.Enables() {
			t.Errorf("CertificationStatus %q should not Enables()", s)
		}
	}
}

// TestCheckoutSessionSameRequest covers SameRequest.
func TestCheckoutSessionSameRequest(t *testing.T) {
	plan := PlanPro
	interval := IntervalYear
	seats := 10
	session := CheckoutSession{
		RequestedPlan:     &plan,
		RequestedInterval: &interval,
		RequestedSeats:    &seats,
	}

	if !session.SameRequest(PlanPro, IntervalYear, 10) {
		t.Error("SameRequest should be true for matching plan/interval/seats")
	}
	if session.SameRequest(PlanStarter, IntervalYear, 10) {
		t.Error("SameRequest should be false for different plan")
	}
	if session.SameRequest(PlanPro, IntervalMonth, 10) {
		t.Error("SameRequest should be false for different interval")
	}
	if session.SameRequest(PlanPro, IntervalYear, 5) {
		t.Error("SameRequest should be false for different seats")
	}

	// nil pointers → false
	empty := CheckoutSession{}
	if empty.SameRequest(PlanPro, IntervalYear, 10) {
		t.Error("SameRequest on nil pointers should be false")
	}
}

// TestLifecycleDecision covers LifecycleDecision.
func TestLifecycleDecision(t *testing.T) {
	now := time.Now()
	past := now.Add(-time.Second)
	future := now.Add(time.Second)

	// Offboarded → always skip
	if got := LifecycleDecision(BillingAccount{IAMLifecycle: LifecycleOffboarded}, now); got != SkipOffboarded {
		t.Errorf("offboarded: got %q, want %q", got, SkipOffboarded)
	}

	// Stale: event time not after last event
	if got := LifecycleDecision(BillingAccount{IAMLastEventAt: &now}, now); got != SkipStale {
		t.Errorf("equal time: got %q, want %q", got, SkipStale)
	}
	if got := LifecycleDecision(BillingAccount{IAMLastEventAt: &future}, now); got != SkipStale {
		t.Errorf("past event: got %q, want %q", got, SkipStale)
	}

	// Fresh event (after last event) → no skip
	if got := LifecycleDecision(BillingAccount{IAMLastEventAt: &past}, now); got != SkipNone {
		t.Errorf("fresh event: got %q, want %q", got, SkipNone)
	}

	// No previous event → no skip
	if got := LifecycleDecision(BillingAccount{}, now); got != SkipNone {
		t.Errorf("no prior event: got %q, want %q", got, SkipNone)
	}
}

// TestFutureTimeClamped covers FutureTimeClamped.
func TestFutureTimeClamped(t *testing.T) {
	now := time.Now()
	skew := 5 * time.Minute

	// Event is well in the future beyond skew → clamped
	if !FutureTimeClamped(now.Add(10*time.Minute), now, skew) {
		t.Error("event 10m ahead should be clamped with 5m skew")
	}

	// Event is exactly at skew boundary → not clamped (not strictly after)
	if FutureTimeClamped(now.Add(skew), now, skew) {
		t.Error("event exactly at skew boundary should not be clamped")
	}

	// Event is in the past → not clamped
	if FutureTimeClamped(now.Add(-time.Minute), now, skew) {
		t.Error("past event should not be clamped")
	}
}

// TestSeatsProjectable covers SeatsProjectable.
func TestSeatsProjectable(t *testing.T) {
	for _, s := range []SubscriptionStatus{StatusActive, StatusPastDue} {
		if !SeatsProjectable(s) {
			t.Errorf("SeatsProjectable(%q) should be true", s)
		}
	}
	for _, s := range []SubscriptionStatus{StatusIncomplete, StatusCancelled, StatusEnded} {
		if SeatsProjectable(s) {
			t.Errorf("SeatsProjectable(%q) should be false", s)
		}
	}
}

// TestEventTypeAndTenantMethods covers all 6 EventType() and Tenant()
// implementations on the payload types.
func TestEventTypeAndTenantMethods(t *testing.T) {
	tenantID := "tenant-abc"
	now := time.Now()

	payloads := []EventPayload{
		TenantPlanChanged{TenantID: tenantID, EffectiveAt: now},
		TenantSeatsChanged{TenantID: tenantID},
		TenantPaymentPastDue{TenantID: tenantID},
		TenantSubscriptionCancelled{TenantID: tenantID},
		TenantReactivated{TenantID: tenantID},
		TenantQuotaAddOnChanged{TenantID: tenantID},
	}
	expectedTypes := []EventType{
		EventTenantPlanChanged,
		EventTenantSeatsChanged,
		EventTenantPaymentPastDue,
		EventTenantSubscriptionCancelled,
		EventTenantReactivated,
		EventTenantQuotaAddOnChanged,
	}

	for i, p := range payloads {
		if got := p.EventType(); got != expectedTypes[i] {
			t.Errorf("[%d] EventType() = %q, want %q", i, got, expectedTypes[i])
		}
		if got := p.Tenant(); got != tenantID {
			t.Errorf("[%d] Tenant() = %q, want %q", i, got, tenantID)
		}
	}
}

// TestObjectKindForMissingCases covers any ObjectKindFor branches not hit by
// TestPaymentEventKinds: KindCheckoutCompleted, KindPaymentMethodSet,
// KindInvoiceUpdated, KindInvoicePaymentFailed, KindPaymentActionRequired,
// KindDisputeUpdated.
func TestObjectKindForMissingCases(t *testing.T) {
	cases := map[NormalisedKind]ProviderObjectKind{
		KindCheckoutCompleted:     ObjectCheckoutSession,
		KindPaymentMethodSet:      ObjectCheckoutSession,
		KindInvoiceUpdated:        ObjectInvoice,
		KindInvoicePaymentFailed:  ObjectInvoice,
		KindPaymentActionRequired: ObjectInvoice,
		KindDisputeUpdated:        ObjectDispute,
	}
	for kind, want := range cases {
		if got := ObjectKindFor(kind); got != want {
			t.Errorf("ObjectKindFor(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestEventValidationRejections(t *testing.T) {
	now := time.Now()
	neg, one := -1, int64(1)
	wantInvalid(t, "plan values", TenantPlanChanged{TenantID: "t", BillingRef: "b", EffectiveAt: now, Plan: "x", PreviousPlan: PlanPro}.Validate(), "plan and previous_plan")
	wantInvalid(t, "plan required", TenantPlanChanged{TenantID: "t"}.Validate(), "required")
	wantInvalid(t, "direction", TenantPlanChanged{TenantID: "t", BillingRef: "b", EffectiveAt: now, Plan: PlanPro, PreviousPlan: PlanStarter, Direction: "sideways"}.Validate(), "direction")

	wantInvalid(t, "seats tenant", TenantSeatsChanged{LicensedSeats: 1, Reason: SeatsPurchase}.Validate(), "tenant_id")
	wantInvalid(t, "previous seats", TenantSeatsChanged{TenantID: "t", LicensedSeats: 1, PreviousLicensedSeats: &neg, Reason: SeatsPurchase}.Validate(), "previous_licensed_seats")
	wantInvalid(t, "deferral pair", TenantSeatsChanged{TenantID: "t", LicensedSeats: 1, Reason: SeatsPurchase, DeferredAmountMinor: &one}.Validate(), "go together")
	wantInvalid(t, "deferral reason", TenantSeatsChanged{TenantID: "t", LicensedSeats: 1, Reason: SeatsRenewal, DeferredAmountMinor: &one, DeferralReason: DeferralBelowProviderMinimum}.Validate(), "only reported on reason=purchase")

	wantInvalid(t, "deferral amount", TenantSeatsChanged{TenantID: "t", LicensedSeats: 1, Reason: SeatsPurchase, DeferredAmountMinor: &one, DeferralReason: "other"}.Validate(), "below_provider_minimum")
	wantInvalid(t, "past due required", TenantPaymentPastDue{TenantID: "t"}.Validate(), "required")
	wantInvalid(t, "past due currency", TenantPaymentPastDue{TenantID: "t", InvoiceRef: "i", PastDueSince: now, AmountDue: &Money{AmountMinor: 1, Currency: "usd"}}.Validate(), "ISO 4217")

	wantInvalid(t, "cancel required", TenantSubscriptionCancelled{TenantID: "t", Reason: CancelCustomer}.Validate(), "required")
	wantInvalid(t, "cancel reason", TenantSubscriptionCancelled{TenantID: "t", CancelledAt: now, Reason: "whim"}.Validate(), "not allowed")

	wantInvalid(t, "reactivated required", TenantReactivated{TenantID: "t", Source: ReactivationSource}.Validate(), "required")
	wantInvalid(t, "reactivated source", TenantReactivated{TenantID: "t", ReactivatedAt: now, Source: "core"}.Validate(), "source")

	wantInvalid(t, "reactivated previous", TenantReactivated{TenantID: "t", ReactivatedAt: now, Source: ReactivationSource, PreviousStatus: "active"}.Validate(), "previous_status")
	wantInvalid(t, "addon resource", TenantQuotaAddOnChanged{TenantID: "t", BillingRef: "b", Resource: "seats"}.Validate(), "llm_tokens")
	wantInvalid(t, "addon purchase ref", TenantQuotaAddOnChanged{TenantID: "t", BillingRef: "b", Resource: ResourceLLMTokens, Reason: AddonPurchase, Delta: 1, PurchasedAt: &now, PurchaseRef: "x"}.Validate(), "refund-only")
	wantInvalid(t, "addon pack qty", TenantQuotaAddOnChanged{TenantID: "t", BillingRef: "b", Resource: ResourceLLMTokens, Reason: AddonPurchase, Delta: 1, PurchasedAt: &now, PackQuantity: -1}.Validate(), "pack_quantity")
}
