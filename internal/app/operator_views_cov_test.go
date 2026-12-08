package app

import (
	"context"
	"errors"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ---------------------------------------------------------------------------
// Helpers local to this file
// ---------------------------------------------------------------------------

// stubSubsWithLatest extends stubSubs to implement Latest, which
// GetSubscriptionDetail calls (the embedded port.SubscriptionRepo would panic).
type stubSubsWithLatest struct {
	stubSubs
	latestSub   *domain.Subscription
	latestFound bool
	latestErr   error
}

func (s *stubSubsWithLatest) Latest(_ context.Context, _ string) (domain.Subscription, bool, error) {
	if s.latestSub != nil {
		return *s.latestSub, s.latestFound, s.latestErr
	}
	return domain.Subscription{}, false, s.latestErr
}

// activeSub returns a minimal active subscription with a price item so that
// subscriptionView can build the SubscriptionView without hitting nil stubs.
func activeSub() *domain.Subscription {
	return &domain.Subscription{
		BillingSubscriptionID: "sub_1",
		TenantID:              tenantA,
		Provider:              "manual",
		Plan:                  domain.PlanStarter,
		Interval:              domain.IntervalMonth,
		Status:                domain.StatusActive,
		AutoRenew:             true,
		RecordVersion:         1,
	}
}

// activePriceItem is the SubscriptionItem returned by stubSubs.Item.
func activePriceItem() domain.SubscriptionItem {
	return domain.SubscriptionItem{
		BillingSubscriptionID: "sub_1",
		PriceID:               "price_1",
		Quantity:              5,
	}
}

// activePlanPrice is the PlanPrice returned by stubPrices.Get.
func activePlanPrice() domain.PlanPrice {
	return domain.PlanPrice{
		PriceID:         "price_1",
		Plan:            domain.PlanStarter,
		Interval:        domain.IntervalMonth,
		Currency:        "USD",
		UnitAmountMinor: 1000,
		Provider:        "manual",
	}
}

// buildDetailService builds a Service wired for GetSubscriptionDetail:
// account, sub with Latest, item and price are all pre-populated.
func buildDetailService(opts ...func(*Service)) *Service {
	sub := activeSub()
	return buildService(append([]func(*Service){
		func(s *Service) {
			s.Accounts = &stubAccounts{acct: manualAccount()}
			s.Subs = &stubSubsWithLatest{
				stubSubs:    stubSubs{sub: sub, item: activePriceItem()},
				latestSub:   sub,
				latestFound: true,
			}
			s.Prices = &stubPrices{price: activePlanPrice()}
		},
	}, opts...)...)
}

// ---------------------------------------------------------------------------
// B-O7: GetSubscriptionDetail
// ---------------------------------------------------------------------------

func TestGetSubscriptionDetail_Success(t *testing.T) {
	svc := buildDetailService()
	out, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.BillingSubscriptionID != "sub_1" {
		t.Errorf("unexpected sub id: %s", out.BillingSubscriptionID)
	}
	if out.PlanChanges == nil {
		t.Error("PlanChanges should be non-nil")
	}
	if out.SeatChangeSchedules == nil {
		t.Error("SeatChangeSchedules should be non-nil")
	}
	if out.Ledger == nil {
		t.Error("Ledger should be non-nil")
	}
}

func TestGetSubscriptionDetail_AccountNotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{} // acct=nil → ErrSubscriptionNotFound
		s.Subs = &stubSubsWithLatest{}
	})
	_, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if err == nil {
		t.Fatal("expected error when account not found")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.DomainError, got %T", err)
	}
}

func TestGetSubscriptionDetail_SubscriptionNotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: manualAccount()}
		s.Subs = &stubSubsWithLatest{latestFound: false} // no subscription
	})
	_, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if err == nil {
		t.Fatal("expected error when subscription not found")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.DomainError, got %T", err)
	}
	if de.Code != domain.ErrSubscriptionNotFound {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

func TestGetSubscriptionDetail_LedgerExcerptIncluded(t *testing.T) {
	svc := buildDetailService(func(s *Service) {
		s.Ledger = &stubLedgerReader{
			excerpts: []port.LedgerExcerpt{
				{ProviderEventID: "evt_1", EventType: "invoice.paid", Status: "processed", ReceivedAt: now},
			},
		}
	})
	out, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Ledger) != 1 {
		t.Errorf("expected 1 ledger row, got %d", len(out.Ledger))
	}
	if out.Ledger[0].EventType != "invoice.paid" {
		t.Errorf("unexpected event type: %s", out.Ledger[0].EventType)
	}
}

func TestGetSubscriptionDetail_SagaIncluded(t *testing.T) {
	svc := buildDetailService(func(s *Service) {
		s.Sagas = &stubSagas{
			saga:  domain.ConversionSaga{SagaID: "saga_1", BillingSubscriptionID: "sub_1"},
			found: true,
		}
	})
	out, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Saga == nil {
		t.Error("expected non-nil Saga in output")
	}
}

// ---------------------------------------------------------------------------
// B-O6: GetReconciliationRun
// ---------------------------------------------------------------------------

func TestGetReconciliationRun_Success(t *testing.T) {
	run := port.ReconRun{
		RunID:    "run_1",
		Provider: "stripe",
		Status:   "completed",
		Counts:   map[string]int{"subscriptions": 10, "findings": 2},
	}
	findings := []port.ReconFinding{
		{TenantID: tenantA, Kind: "status_mismatch"},
	}
	svc := buildService(func(s *Service) {
		s.Recon = &stubRecon{run: run, findings: findings, found: true}
	})
	out, err := svc.GetReconciliationRun(context.Background(), Caller{}, "run_1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.RunID != "run_1" {
		t.Errorf("unexpected run id: %s", out.RunID)
	}
	if out.Status != "completed" {
		t.Errorf("unexpected status: %s", out.Status)
	}
	if len(out.Findings) != 1 {
		t.Errorf("expected 1 finding, got %d", len(out.Findings))
	}
	if out.Findings[0].Kind != "status_mismatch" {
		t.Errorf("unexpected finding kind: %s", out.Findings[0].Kind)
	}
}

func TestGetReconciliationRun_NotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Recon = &stubRecon{found: false}
	})
	_, err := svc.GetReconciliationRun(context.Background(), Caller{}, "run_missing")
	if err == nil {
		t.Fatal("expected error for missing run")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.DomainError, got %T", err)
	}
	if de.Code != domain.ErrRunNotFound {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

func TestGetReconciliationRun_RepoError(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Recon = &stubRecon{err: errors.New("db error")}
	})
	_, err := svc.GetReconciliationRun(context.Background(), Caller{}, "run_1")
	if err == nil {
		t.Fatal("expected error from repo failure")
	}
}

func TestGetReconciliationRun_EmptyFindings(t *testing.T) {
	run := port.ReconRun{RunID: "run_2", Status: "completed"}
	svc := buildService(func(s *Service) {
		s.Recon = &stubRecon{run: run, findings: nil, found: true}
	})
	out, err := svc.GetReconciliationRun(context.Background(), Caller{}, "run_2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Findings == nil {
		t.Error("Findings should be non-nil empty slice")
	}
	if len(out.Findings) != 0 {
		t.Errorf("expected 0 findings, got %d", len(out.Findings))
	}
}

// ---------------------------------------------------------------------------
// B-O4: ListInvoicesForOperator
// ---------------------------------------------------------------------------

func TestListInvoicesForOperator_ReturnsEmptyList(t *testing.T) {
	svc := buildService()
	out, err := svc.ListInvoicesForOperator(context.Background(), Caller{}, tenantA, InvoiceFilter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Items == nil {
		t.Error("expected non-nil Items")
	}
	if len(out.Items) != 0 {
		t.Errorf("expected 0 items, got %d", len(out.Items))
	}
}

func TestListInvoicesForOperator_ReturnsRows(t *testing.T) {
	rows := []port.InvoiceRow{
		{InvoiceID: "inv_1", Kind: "subscription_cycle", Status: "paid", AmountDueMinor: 2000, AmountPaidMinor: 2000, Currency: "USD"},
		{InvoiceID: "inv_2", Kind: "subscription_cycle", Status: "draft", AmountDueMinor: 500, Currency: "USD"},
	}
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoicesWithList{rows: rows}
	})
	out, err := svc.ListInvoicesForOperator(context.Background(), Caller{}, tenantA, InvoiceFilter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(out.Items))
	}
	if out.Items[0].InvoiceID != "inv_1" {
		t.Errorf("unexpected invoice id: %s", out.Items[0].InvoiceID)
	}
	// Refunds should be initialized as empty (not nil)
	if out.Items[0].Refunds == nil {
		t.Error("Refunds should be non-nil")
	}
}

func TestListInvoicesForOperator_InvoiceListError(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{err: errors.New("db error")}
	})
	_, err := svc.ListInvoicesForOperator(context.Background(), Caller{}, tenantA, InvoiceFilter{})
	if err == nil {
		t.Fatal("expected error from invoice list failure")
	}
}

func TestListInvoicesForOperator_PaginationNextCursor(t *testing.T) {
	// 3 rows, limit=2 → returns 2 items and sets NextCursor
	rows := make([]port.InvoiceRow, 3)
	for i := range rows {
		rows[i] = port.InvoiceRow{InvoiceID: "inv_" + string(rune('A'+i)), Kind: "subscription_cycle", Status: "paid", Currency: "USD"}
	}
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoicesWithList{rows: rows}
	})
	out, err := svc.ListInvoicesForOperator(context.Background(), Caller{}, tenantA, InvoiceFilter{Page: Page{Limit: 2}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 2 {
		t.Errorf("expected 2 items, got %d", len(out.Items))
	}
	if out.NextCursor == nil {
		t.Error("expected NextCursor to be set")
	}
}

// ---------------------------------------------------------------------------
// B-O5: StartReconciliation
// ---------------------------------------------------------------------------

func TestStartReconciliation_Success(t *testing.T) {
	svc := buildService()
	req := ReconciliationRequest{
		Provider:    "stripe",
		WindowStart: now.AddDate(0, 0, -7),
		WindowEnd:   now,
		Reason:      "monthly reconciliation check",
	}
	out, err := svc.StartReconciliation(context.Background(), Caller{UserID: "op_user"}, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.RunID == "" {
		t.Error("expected non-empty RunID")
	}
	if out.Status != "queued" {
		t.Errorf("unexpected status: %s", out.Status)
	}
}

func TestStartReconciliation_WindowTooLarge(t *testing.T) {
	svc := buildService()
	req := ReconciliationRequest{
		Provider:    "stripe",
		WindowStart: now.AddDate(0, 0, -40),
		WindowEnd:   now,
		Reason:      "big window test for validation",
	}
	_, err := svc.StartReconciliation(context.Background(), Caller{}, req)
	if err == nil {
		t.Fatal("expected validation error for window > 35 days")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.DomainError, got %T", err)
	}
	if de.Code != domain.ErrValidation {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

// countingChanges returns an error only on the Nth call to Open, so that
// subscriptionView's call (call 1) succeeds and GetSubscriptionDetail's
// explicit call (call 2 at line 82) is the one that fails.
type countingChanges struct {
	stubChanges
	failAfter int
	calls     int
	failErr   error
}

func (c *countingChanges) Open(ctx context.Context, tenantID string) (domain.PlanChangeRequest, bool, error) {
	c.calls++
	if c.calls > c.failAfter {
		return domain.PlanChangeRequest{}, false, c.failErr
	}
	return c.stubChanges.Open(ctx, tenantID)
}

// TestGetSubscriptionDetail_ChangesError covers the error return when
// Changes.Open fails at line 83 of operator_views.go.
// subscriptionView (conversion.go:94) calls Changes.Open first (call 1 —
// must succeed). GetSubscriptionDetail then calls it again at line 82 (call 2
// — must fail). countingChanges lets the first call pass and fails the second.
func TestGetSubscriptionDetail_ChangesError(t *testing.T) {
	changesErr := errors.New("changes repo error")
	svc := buildDetailService(func(s *Service) {
		s.Changes = &countingChanges{failAfter: 1, failErr: changesErr}
	})
	_, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if !errors.Is(err, changesErr) {
		t.Fatalf("expected changes error, got %v", err)
	}
}

// scheduleLatestErr embeds stubSchedules (so Open succeeds) but overrides
// Latest to return an error — isolating the Schedules.Latest failure at
// operator_views.go line 103 from the Schedules.Open call in subscriptionView.
type scheduleLatestErr struct {
	stubSchedules
	latestErr error
}

func (s *scheduleLatestErr) Latest(_ context.Context, _ string) (domain.SeatChangeSchedule, bool, error) {
	return domain.SeatChangeSchedule{}, false, s.latestErr
}

// TestGetSubscriptionDetail_SchedulesError covers the error return when
// Schedules.Latest fails at line 103 of operator_views.go.
// subscriptionView uses Schedules.Open (a different method, must succeed);
// only the Schedules.Latest at line 103 should fail.
func TestGetSubscriptionDetail_SchedulesError(t *testing.T) {
	schedsErr := errors.New("schedules repo error")
	svc := buildDetailService(func(s *Service) {
		s.Changes = &countingChanges{failAfter: 1}
		s.Schedules = &scheduleLatestErr{latestErr: schedsErr}
	})
	_, err := svc.GetSubscriptionDetail(context.Background(), Caller{}, tenantA)
	if !errors.Is(err, schedsErr) {
		t.Fatalf("expected schedules error, got %v", err)
	}
}

// TestInt64Field covers the float64 and int branches (the int64 branch is
// already exercised by operator_views integration tests).
func TestInt64Field_AllBranches(t *testing.T) {
	if v, ok := int64Field(float64(42.9)); !ok || v != 42 {
		t.Errorf("float64: got (%d,%v), want (42,true)", v, ok)
	}
	if v, ok := int64Field(int(99)); !ok || v != 99 {
		t.Errorf("int: got (%d,%v), want (99,true)", v, ok)
	}
	if v, ok := int64Field(int64(7)); !ok || v != 7 {
		t.Errorf("int64: got (%d,%v), want (7,true)", v, ok)
	}
	if _, ok := int64Field("string"); ok {
		t.Error("string: expected ok=false")
	}
}
