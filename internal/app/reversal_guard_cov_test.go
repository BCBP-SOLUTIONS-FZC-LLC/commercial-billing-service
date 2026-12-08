package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// validQuotaPayload builds a minimal valid TenantQuotaAddOnChanged (purchase).
func validQuotaPayload() domain.TenantQuotaAddOnChanged {
	at := time.Now()
	return domain.TenantQuotaAddOnChanged{
		TenantID:    tenantA,
		BillingRef:  "ref-001",
		Resource:    domain.ResourceLLMTokens,
		Reason:      domain.AddonPurchase,
		Delta:       1000,
		PurchasedAt: &at,
	}
}

// validPlanChangedPayload builds a minimal valid TenantPlanChanged.
func validPlanChangedPayload() domain.TenantPlanChanged {
	return domain.TenantPlanChanged{
		TenantID:     tenantA,
		BillingRef:   "ref-002",
		Plan:         domain.PlanPro,
		PreviousPlan: domain.PlanStarter,
		EffectiveAt:  time.Now(),
	}
}

// validSeatsChangedPayload builds a minimal valid TenantSeatsChanged.
func validSeatsChangedPayload() domain.TenantSeatsChanged {
	return domain.TenantSeatsChanged{
		TenantID:      tenantA,
		LicensedSeats: 5,
		Reason:        domain.SeatsConversion,
	}
}

// ---------------------------------------------------------------------------
// coreBound
// ---------------------------------------------------------------------------

func TestCoreBoundTenantPlanChanged(t *testing.T) {
	if !coreBound(domain.TenantPlanChanged{TenantID: tenantA}) {
		t.Error("TenantPlanChanged should be core-bound")
	}
}

func TestCoreBoundTenantSeatsChanged(t *testing.T) {
	if !coreBound(domain.TenantSeatsChanged{TenantID: tenantA}) {
		t.Error("TenantSeatsChanged should be core-bound")
	}
}

func TestCoreBoundTenantPaymentPastDue(t *testing.T) {
	if !coreBound(domain.TenantPaymentPastDue{TenantID: tenantA}) {
		t.Error("TenantPaymentPastDue should be core-bound")
	}
}

func TestCoreBoundTenantSubscriptionCancelled(t *testing.T) {
	if !coreBound(domain.TenantSubscriptionCancelled{TenantID: tenantA}) {
		t.Error("TenantSubscriptionCancelled should be core-bound")
	}
}

func TestCoreBoundTenantReactivated(t *testing.T) {
	if !coreBound(domain.TenantReactivated{TenantID: tenantA}) {
		t.Error("TenantReactivated should be core-bound")
	}
}

func TestCoreBoundNonCoreEvent(t *testing.T) {
	// TenantQuotaAddOnChanged is not core-bound.
	if coreBound(domain.TenantQuotaAddOnChanged{TenantID: tenantA}) {
		t.Error("TenantQuotaAddOnChanged should not be core-bound")
	}
}

// ---------------------------------------------------------------------------
// conversionUnwinding
// ---------------------------------------------------------------------------

func TestConversionUnwindingNoSubscription(t *testing.T) {
	subs := &stubSubs{sub: nil}
	sagas := &stubSagas{found: false}
	unwinding, err := conversionUnwinding(context.Background(), subs, sagas, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if unwinding {
		t.Error("expected unwinding=false when no live subscription")
	}
}

func TestConversionUnwindingSagaReverting(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-rev",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	subs := &stubSubs{sub: sub}
	sagas := &stubSagas{
		saga:  domain.ConversionSaga{State: domain.SagaReverting},
		found: true,
	}
	unwinding, err := conversionUnwinding(context.Background(), subs, sagas, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !unwinding {
		t.Error("expected unwinding=true for SagaReverting")
	}
}

func TestConversionUnwindingSagaRefundPending(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-ref",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	subs := &stubSubs{sub: sub}
	sagas := &stubSagas{
		saga:  domain.ConversionSaga{State: domain.SagaRefundPending},
		found: true,
	}
	unwinding, err := conversionUnwinding(context.Background(), subs, sagas, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !unwinding {
		t.Error("expected unwinding=true for SagaRefundPending")
	}
}

func TestConversionUnwindingSagaCompleted(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-done",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	subs := &stubSubs{sub: sub}
	// SagaConfirmed is a terminal "done" state; not reverting/refunding.
	sagas := &stubSagas{
		saga:  domain.ConversionSaga{State: domain.SagaConfirmed},
		found: true,
	}
	unwinding, err := conversionUnwinding(context.Background(), subs, sagas, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if unwinding {
		t.Error("expected unwinding=false for SagaConfirmed")
	}
}

func TestConversionUnwindingNoSaga(t *testing.T) {
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-nosaga",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	subs := &stubSubs{sub: sub}
	sagas := &stubSagas{found: false}
	unwinding, err := conversionUnwinding(context.Background(), subs, sagas, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if unwinding {
		t.Error("expected unwinding=false when no saga found")
	}
}

func TestConversionUnwindingNilSagaRepo(t *testing.T) {
	subs := &stubSubs{sub: &domain.Subscription{TenantID: tenantA, Status: domain.StatusActive}}
	unwinding, err := conversionUnwinding(context.Background(), subs, nil, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if unwinding {
		t.Error("expected unwinding=false when sagas repo is nil")
	}
}

// ---------------------------------------------------------------------------
// Service.emit
// ---------------------------------------------------------------------------

func TestEmitNonCoreBoundEventEnqueued(t *testing.T) {
	enq := &fakeEnqueuer{}
	s := buildService(func(s *Service) {
		s.Events = enq
	})
	err := s.emit(context.Background(), validQuotaPayload(), port.EventMeta{})
	if err != nil {
		t.Fatalf("emit non-core-bound: unexpected error: %v", err)
	}
	if len(enq.got) != 1 {
		t.Fatalf("expected 1 enqueued event, got %d", len(enq.got))
	}
}

func TestEmitCoreBoundEventNoActiveSagaEnqueued(t *testing.T) {
	enq := &fakeEnqueuer{}
	s := buildService(func(s *Service) {
		s.Events = enq
		// stubSubs returns no live subscription → conversionUnwinding = false.
		s.Subs = &stubSubs{sub: nil}
		s.Sagas = &stubSagas{found: false}
	})
	err := s.emit(context.Background(), validPlanChangedPayload(), port.EventMeta{})
	if err != nil {
		t.Fatalf("emit core-bound with no saga: unexpected error: %v", err)
	}
	if len(enq.got) != 1 {
		t.Fatalf("expected 1 enqueued event, got %d", len(enq.got))
	}
}

func TestEmitCoreBoundEventRevertingSagaBlocked(t *testing.T) {
	enq := &fakeEnqueuer{}
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-blk",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	s := buildService(func(s *Service) {
		s.Events = enq
		s.Subs = &stubSubs{sub: sub}
		s.Sagas = &stubSagas{
			saga:  domain.ConversionSaga{State: domain.SagaReverting},
			found: true,
		}
	})
	err := s.emit(context.Background(), validPlanChangedPayload(), port.EventMeta{})
	if !errors.Is(err, errConversionUnwinding) {
		t.Fatalf("emit with reverting saga: got %v, want errConversionUnwinding", err)
	}
	if len(enq.got) != 0 {
		t.Fatalf("expected no enqueued events, got %d", len(enq.got))
	}
}

func TestEmitCoreBoundEventRefundPendingSagaBlocked(t *testing.T) {
	enq := &fakeEnqueuer{}
	sub := &domain.Subscription{
		BillingSubscriptionID: "sub-ref",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
	s := buildService(func(s *Service) {
		s.Events = enq
		s.Subs = &stubSubs{sub: sub}
		s.Sagas = &stubSagas{
			saga:  domain.ConversionSaga{State: domain.SagaRefundPending},
			found: true,
		}
	})
	err := s.emit(context.Background(), validSeatsChangedPayload(), port.EventMeta{})
	if !errors.Is(err, errConversionUnwinding) {
		t.Fatalf("emit with refund-pending saga: got %v, want errConversionUnwinding", err)
	}
}

// TestSagaCloseRefunded_SagasGetError covers line 173 of operator_conversion.go:
// when Sagas.Get returns a repo error, sagaCloseRefunded propagates it.
func TestSagaCloseRefunded_SagasGetError(t *testing.T) {
	sagaErr := errors.New("saga repo error")
	s := buildService(func(s *Service) {
		s.Sagas = &stubSagas{err: sagaErr}
	})
	_, err := s.sagaCloseRefunded(context.Background(), Caller{TenantID: tenantA}, tenantA, "saga_1", SagaActionRequest{Reason: "test"})
	if !errors.Is(err, sagaErr) {
		t.Fatalf("expected saga error, got %v", err)
	}
}

// TestSagaCloseRefunded_SagaNotFound covers line 176 of operator_conversion.go:
// when Sagas.Get returns found=false, sagaCloseRefunded returns ErrSagaNotFound.
func TestSagaCloseRefunded_SagaNotFound(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Sagas = &stubSagas{found: false}
	})
	_, err := s.sagaCloseRefunded(context.Background(), Caller{TenantID: tenantA}, tenantA, "saga_1", SagaActionRequest{Reason: "test"})
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code != domain.ErrSagaNotFound {
		t.Fatalf("expected ErrSagaNotFound, got %v", err)
	}
}
