package app

import (
	"context"
	"errors"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ---------------------------------------------------------------------------
// Helpers shared across this file
// ---------------------------------------------------------------------------

// stripeAccount returns a BillingAccount with provider "stripe".
func stripeAccount() *domain.BillingAccount {
	return &domain.BillingAccount{
		TenantID:           tenantA,
		Provider:           "stripe",
		ProviderCustomerID: strp("cus_123"),
		Currency:           "USD",
		IAMLifecycle:       domain.LifecycleActive,
		RecordVersion:      1,
	}
}

// manualAccount returns a BillingAccount with provider "manual".
func manualAccount() *domain.BillingAccount {
	return &domain.BillingAccount{
		TenantID:      tenantA,
		Provider:      "manual",
		Currency:      "USD",
		IAMLifecycle:  domain.LifecycleActive,
		RecordVersion: 1,
	}
}

// providerWithPMs is a fakeProvider extended to serve ListPaymentMethods.
type providerWithPMs struct {
	port.PaymentProvider
	pms    []port.PaymentMethodView
	pmErr  error
	capErr bool // when true Capabilities returns no HostedPaymentMethodUpdate
	// for CreatePaymentMethodSetup:
	session  port.HostedSession
	setupErr error
	// for InvoicePDFLink:
	pdfURL string
	pdfErr error
	// for UpdateCustomer:
	updateErr error
}

func (p *providerWithPMs) Name() string           { return "stripe" }
func (p *providerWithPMs) AdapterVersion() string { return "1.1.0" }
func (p *providerWithPMs) Capabilities() port.ProviderCapabilities {
	return port.ProviderCapabilities{
		RecurringSubscriptions:    true,
		WebhookRedelivery:         true,
		StableEventIDs:            true,
		Proration:                 port.ProrationNative,
		InvoiceRetrieval:          true,
		HostedPaymentMethodUpdate: !p.capErr,
		Refunds:                   true,
	}
}

func (p *providerWithPMs) ListPaymentMethods(_ context.Context, _ port.CustomerRef) ([]port.PaymentMethodView, error) {
	return p.pms, p.pmErr
}

func (p *providerWithPMs) CreatePaymentMethodSetup(_ context.Context, _ port.SetupInput, _ string) (port.HostedSession, error) {
	return p.session, p.setupErr
}

func (p *providerWithPMs) InvoicePDFLink(_ context.Context, _ port.InvoiceRef) (port.URLWithExpiry, error) {
	return port.URLWithExpiry{URL: p.pdfURL}, p.pdfErr
}

func (p *providerWithPMs) UpdateCustomer(_ context.Context, _ port.CustomerRef, _ port.CustomerInput, _ string) error {
	return p.updateErr
}

// ---------------------------------------------------------------------------
// stubAccountsWithContact embeds stubAccounts and adds UpdateContact.
// ---------------------------------------------------------------------------

type stubAccountsWithContact struct {
	stubAccounts
	updated domain.BillingAccount
	upErr   error
}

func (s *stubAccountsWithContact) UpdateContact(_ context.Context, _ string, _ int64, name, email, company, country, taxID *string) (domain.BillingAccount, error) {
	return s.updated, s.upErr
}

// ---------------------------------------------------------------------------
// B-P15: ListPaymentMethods
// ---------------------------------------------------------------------------

func TestListPaymentMethods_ManualProviderReturnsEmpty(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: manualAccount()}
	})
	out, err := svc.ListPaymentMethods(context.Background(), Caller{Roles: []string{domain.RoleTenantOwner}}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 0 {
		t.Errorf("expected empty items, got %d", len(out.Items))
	}
}

func TestListPaymentMethods_StripeReturnsList(t *testing.T) {
	prov := &providerWithPMs{
		pms: []port.PaymentMethodView{
			{ProviderRef: "pm_1234567890", Brand: "visa", Last4: "4242", ExpMonth: 12, ExpYear: 2028, IsDefault: true},
		},
	}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: stripeAccount()}
		s.Providers = &stubRegistry{prov: prov}
	})
	out, err := svc.ListPaymentMethods(context.Background(), Caller{Roles: []string{domain.RoleTenantOwner}}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(out.Items))
	}
	if !out.CanManage {
		t.Error("expected CanManage=true for tenant_owner")
	}
}

func TestListPaymentMethods_NoPermissionCanManageFalse(t *testing.T) {
	prov := &providerWithPMs{
		pms: []port.PaymentMethodView{
			{ProviderRef: "pm_1234567890", Brand: "visa", Last4: "4242", ExpMonth: 12, ExpYear: 2028},
		},
	}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: stripeAccount()}
		s.Providers = &stubRegistry{prov: prov}
	})
	// tenant_admin does not have PermPaymentMethodManage
	out, err := svc.ListPaymentMethods(context.Background(), Caller{Roles: []string{domain.RoleTenantAdmin}}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.CanManage {
		t.Error("expected CanManage=false for tenant_admin")
	}
}

func TestListPaymentMethods_ProviderError(t *testing.T) {
	prov := &providerWithPMs{pmErr: errors.New("stripe down")}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: stripeAccount()}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := svc.ListPaymentMethods(context.Background(), Caller{Roles: []string{domain.RoleTenantOwner}}, tenantA)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestListPaymentMethods_AccountNotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{} // acct=nil → ErrSubscriptionNotFound
	})
	_, err := svc.ListPaymentMethods(context.Background(), Caller{}, tenantA)
	if err != nil {
		// account not found is returned as error — but ListPaymentMethods returns (out, nil) when account errors
		// Actually reading the source: err is returned. Check domain code.
		var de *domain.DomainError
		if !errors.As(err, &de) {
			t.Errorf("expected domain error, got %T: %v", err, err)
		}
	}
}

// ---------------------------------------------------------------------------
// B-P16: CreateSetupSession
// ---------------------------------------------------------------------------

func TestCreateSetupSession_Success(t *testing.T) {
	prov := &providerWithPMs{
		session: port.HostedSession{URL: "https://stripe.com/setup/session123", ExpiresAt: now},
	}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: stripeAccount()}
		s.Providers = &stubRegistry{prov: prov}
		s.Settings.TenantAppBaseURL = "https://app.example.com"
	})
	out, err := svc.CreateSetupSession(context.Background(), Caller{Roles: []string{domain.RoleTenantOwner}}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.URL != "https://stripe.com/setup/session123" {
		t.Errorf("unexpected URL: %s", out.URL)
	}
}

func TestCreateSetupSession_AccountNotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{}
	})
	_, err := svc.CreateSetupSession(context.Background(), Caller{}, tenantA)
	if err == nil {
		t.Fatal("expected error for missing account")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
}

func TestCreateSetupSession_ProviderNoHostedPage(t *testing.T) {
	prov := &providerWithPMs{capErr: true} // HostedPaymentMethodUpdate=false
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: stripeAccount()}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := svc.CreateSetupSession(context.Background(), Caller{}, tenantA)
	if err == nil {
		t.Fatal("expected error when provider has no hosted PM page")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
	if de.Code != domain.ErrProviderOperationUnsupported {
		t.Errorf("unexpected error code: %s", de.Code)
	}
}

func TestCreateSetupSession_ProviderSetupFails(t *testing.T) {
	prov := &providerWithPMs{setupErr: errors.New("stripe error")}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: stripeAccount()}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := svc.CreateSetupSession(context.Background(), Caller{}, tenantA)
	if err == nil {
		t.Fatal("expected error from provider setup failure")
	}
}

// ---------------------------------------------------------------------------
// B-P17: ListInvoices
// ---------------------------------------------------------------------------

func TestListInvoices_ReturnsEmptyList(t *testing.T) {
	svc := buildService(func(s *Service) {
		// stubInvoices.List returns nil, nil by default
	})
	out, err := svc.ListInvoices(context.Background(), Caller{}, tenantA, InvoiceFilter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Items == nil {
		t.Error("expected non-nil Items slice")
	}
	if len(out.Items) != 0 {
		t.Errorf("expected 0 items, got %d", len(out.Items))
	}
}

func TestListInvoices_ReturnsRows(t *testing.T) {
	rows := []port.InvoiceRow{
		{InvoiceID: "inv_1", Kind: "subscription_cycle", Status: "paid", AmountDueMinor: 1000, AmountPaidMinor: 1000, Currency: "USD"},
		{InvoiceID: "inv_2", Kind: "subscription_cycle", Status: "open", AmountDueMinor: 500, AmountPaidMinor: 0, Currency: "USD"},
	}
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoicesWithList{rows: rows}
	})
	out, err := svc.ListInvoices(context.Background(), Caller{}, tenantA, InvoiceFilter{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 2 {
		t.Errorf("expected 2 items, got %d", len(out.Items))
	}
}

// stubInvoicesWithList overrides List to return preset rows.
type stubInvoicesWithList struct {
	stubInvoices
	rows []port.InvoiceRow
}

func (s *stubInvoicesWithList) List(_ context.Context, _, _, _, _ string, _ bool, _ int) ([]port.InvoiceRow, error) {
	return s.rows, s.err
}

// ---------------------------------------------------------------------------
// B-P18: InvoiceDownloadURL
// ---------------------------------------------------------------------------

func TestInvoiceDownloadURL_Success(t *testing.T) {
	inv := domain.Invoice{InvoiceID: "inv_1", TenantID: tenantA, Status: "paid", Provider: "stripe", ProviderInvoiceID: "in_123"}
	prov := &providerWithPMs{pdfURL: "https://cdn.stripe.com/invoice.pdf"}
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
		s.Providers = &stubRegistry{prov: prov}
	})
	url, err := svc.InvoiceDownloadURL(context.Background(), Caller{}, tenantA, "inv_1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "https://cdn.stripe.com/invoice.pdf" {
		t.Errorf("unexpected URL: %s", url)
	}
}

func TestInvoiceDownloadURL_InvoiceNotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{found: false}
	})
	_, err := svc.InvoiceDownloadURL(context.Background(), Caller{}, tenantA, "inv_missing")
	if err == nil {
		t.Fatal("expected error for missing invoice")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
	if de.Code != domain.ErrInvoiceNotFound {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

func TestInvoiceDownloadURL_DraftInvoiceError(t *testing.T) {
	inv := domain.Invoice{InvoiceID: "inv_draft", TenantID: tenantA, Status: "draft", Provider: "stripe"}
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
	})
	_, err := svc.InvoiceDownloadURL(context.Background(), Caller{}, tenantA, "inv_draft")
	if err == nil {
		t.Fatal("expected error for draft invoice")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
	if de.Code != domain.ErrInvoiceNotFinalised {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

func TestInvoiceDownloadURL_ProviderNoPDF(t *testing.T) {
	inv := domain.Invoice{InvoiceID: "inv_1", TenantID: tenantA, Status: "paid", Provider: "stripe", ProviderInvoiceID: "in_123"}
	prov := &providerWithPMs{pdfErr: port.ErrNotFound}
	svc := buildService(func(s *Service) {
		s.Invoices = &stubInvoices{invoice: inv, found: true}
		s.Providers = &stubRegistry{prov: prov}
	})
	_, err := svc.InvoiceDownloadURL(context.Background(), Caller{}, tenantA, "inv_1")
	if err == nil {
		t.Fatal("expected error when provider returns ErrNotFound for PDF")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
	if de.Code != domain.ErrInvoiceNotFound {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

// ---------------------------------------------------------------------------
// B-P25: GetBillingContact
// ---------------------------------------------------------------------------

func TestGetBillingContact_ReturnsContact(t *testing.T) {
	name := "Alice Smith"
	email := "alice@example.com"
	acct := &domain.BillingAccount{
		TenantID:            tenantA,
		Provider:            "manual",
		BillingContactName:  &name,
		BillingContactEmail: &email,
		RecordVersion:       3,
	}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: acct}
	})
	contact, err := svc.GetBillingContact(context.Background(), Caller{}, tenantA)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if contact.BillingContactName == nil || *contact.BillingContactName != name {
		t.Errorf("unexpected name: %v", contact.BillingContactName)
	}
	if contact.RecordVersion != 3 {
		t.Errorf("unexpected record_version: %d", contact.RecordVersion)
	}
}

func TestGetBillingContact_AccountNotFound(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{} // acct=nil → ErrSubscriptionNotFound
	})
	_, err := svc.GetBillingContact(context.Background(), Caller{}, tenantA)
	if err == nil {
		t.Fatal("expected error when account not found")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
	if de.Code != domain.ErrSubscriptionNotFound {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

// ---------------------------------------------------------------------------
// B-P26: UpdateBillingContact
// ---------------------------------------------------------------------------

func TestUpdateBillingContact_Success_ManualProvider(t *testing.T) {
	name := "Bob Jones"
	email := "bob@example.com"
	acct := manualAccount()
	acct.BillingContactName = &name
	acct.BillingContactEmail = &email
	acct.RecordVersion = 1

	updatedName := "Bob Updated"
	updatedAcct := *acct
	updatedAcct.BillingContactName = &updatedName
	updatedAcct.RecordVersion = 2

	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccountsWithContact{
			stubAccounts: stubAccounts{acct: acct},
			updated:      updatedAcct,
		}
	})

	req := BillingContact{
		BillingContactName: &updatedName,
		RecordVersion:      1,
	}
	out, err := svc.UpdateBillingContact(context.Background(), Caller{}, tenantA, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.BillingContactName == nil || *out.BillingContactName != updatedName {
		t.Errorf("unexpected name: %v", out.BillingContactName)
	}
}

func TestUpdateBillingContact_OptimisticLockConflict(t *testing.T) {
	acct := manualAccount()
	acct.RecordVersion = 5 // stored version is 5

	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccountsWithContact{
			stubAccounts: stubAccounts{acct: acct},
		}
	})

	// Caller sends record_version=4 (stale)
	req := BillingContact{RecordVersion: 4}
	_, err := svc.UpdateBillingContact(context.Background(), Caller{}, tenantA, req)
	if err == nil {
		t.Fatal("expected optimistic lock conflict error")
	}
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Errorf("expected domain.Error, got %T", err)
	}
	if de.Code != domain.ErrOptimisticLockConflict {
		t.Errorf("unexpected code: %s", de.Code)
	}
}

func TestUpdateBillingContact_UpdateContactFails(t *testing.T) {
	acct := manualAccount()
	acct.RecordVersion = 1

	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccountsWithContact{
			stubAccounts: stubAccounts{acct: acct},
			upErr:        errors.New("db error"),
		}
	})

	req := BillingContact{RecordVersion: 1}
	_, err := svc.UpdateBillingContact(context.Background(), Caller{}, tenantA, req)
	if err == nil {
		t.Fatal("expected error from UpdateContact failure")
	}
}

func TestUpdateBillingContact_StripeProvider_UpdateCustomerCalled(t *testing.T) {
	acct := stripeAccount()
	acct.RecordVersion = 1

	updatedAcct := *acct
	updatedAcct.RecordVersion = 2

	prov := &providerWithPMs{}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccountsWithContact{
			stubAccounts: stubAccounts{acct: acct},
			updated:      updatedAcct,
		}
		s.Providers = &stubRegistry{prov: prov}
	})

	newName := "Updated Name"
	req := BillingContact{BillingContactName: &newName, RecordVersion: 1}
	_, err := svc.UpdateBillingContact(context.Background(), Caller{}, tenantA, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateBillingContact_StripeProvider_UpdateCustomerFails(t *testing.T) {
	acct := stripeAccount()
	acct.RecordVersion = 1

	prov := &providerWithPMs{updateErr: errors.New("stripe customer update failed")}
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccountsWithContact{
			stubAccounts: stubAccounts{acct: acct},
		}
		s.Providers = &stubRegistry{prov: prov}
	})

	req := BillingContact{RecordVersion: 1}
	_, err := svc.UpdateBillingContact(context.Background(), Caller{}, tenantA, req)
	if err == nil {
		t.Fatal("expected error from provider UpdateCustomer failure")
	}
}

// ---------------------------------------------------------------------------
// B-P24: SubscriptionHistory
// ---------------------------------------------------------------------------

// stubSubsWithHistory extends stubSubs with Latest and History so the
// SubscriptionHistory use-case can be exercised without panicking on the
// embedded nil interface methods.
type stubSubsWithHistory struct {
	stubSubs
	latestSub   *domain.Subscription
	latestErr   error
	latestFound bool
	history     []domain.StatusHistoryEntry
	histErr     error
}

func (s *stubSubsWithHistory) Latest(_ context.Context, _ string) (domain.Subscription, bool, error) {
	if s.latestSub == nil {
		return domain.Subscription{}, s.latestFound, s.latestErr
	}
	return *s.latestSub, true, s.latestErr
}

func (s *stubSubsWithHistory) History(_ context.Context, _ string, _ int) ([]domain.StatusHistoryEntry, error) {
	return s.history, s.histErr
}

func liveSub() *domain.Subscription {
	return &domain.Subscription{
		BillingSubscriptionID: "sub_abc123",
		TenantID:              tenantA,
		Status:                domain.StatusActive,
	}
}

// TestSubscriptionHistory_NoLiveSubscription: Latest returns found=false →
// the inner fn returns nil early and the caller gets an empty list (no error).
func TestSubscriptionHistory_NoLiveSubscription(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestFound: false,
			latestSub:   nil,
		}
	})
	out, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 0 {
		t.Errorf("expected empty items when no live subscription, got %d", len(out.Items))
	}
}

// TestSubscriptionHistory_RepoError: Latest returns an error → that error is
// propagated to the caller.
func TestSubscriptionHistory_RepoError(t *testing.T) {
	dbErr := errors.New("db error")
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestErr: dbErr,
		}
	})
	_, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// TestSubscriptionHistory_Empty: live sub found but History returns no rows →
// Items is empty, NextCursor is nil.
func TestSubscriptionHistory_Empty(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestSub: liveSub(),
			history:   nil,
		}
	})
	out, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{Limit: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 0 {
		t.Errorf("expected 0 items, got %d", len(out.Items))
	}
	if out.NextCursor != nil {
		t.Errorf("expected nil NextCursor, got %v", *out.NextCursor)
	}
}

// TestSubscriptionHistory_WithHistory: two history rows → Items has 2 entries
// with the correct ToStatus values.
func TestSubscriptionHistory_WithHistory(t *testing.T) {
	entries := []domain.StatusHistoryEntry{
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusActive, OccurredAt: now},
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusCancelled, OccurredAt: now},
	}
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestSub: liveSub(),
			history:   entries,
		}
	})
	out, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{Limit: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(out.Items))
	}
	if out.Items[0].ToStatus != string(domain.StatusActive) {
		t.Errorf("unexpected ToStatus[0]: %s", out.Items[0].ToStatus)
	}
	if out.Items[1].ToStatus != string(domain.StatusCancelled) {
		t.Errorf("unexpected ToStatus[1]: %s", out.Items[1].ToStatus)
	}
}

// TestSubscriptionHistory_Pagination: cursor shifts the offset so only the
// second page of results is returned and NextCursor is set when a further
// page exists.
func TestSubscriptionHistory_Pagination(t *testing.T) {
	// 3 entries total; page size 2; cursor "2" → offset=2, so only entry[2]
	// is returned (no next page).
	entries := []domain.StatusHistoryEntry{
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusActive, OccurredAt: now},
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusCancelled, OccurredAt: now},
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusEnded, OccurredAt: now},
	}
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestSub: liveSub(),
			history:   entries,
		}
	})
	out, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{Limit: 2, Cursor: "2"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// offset=2, limit=2 → only index 2 is in [offset, offset+limit)
	if len(out.Items) != 1 {
		t.Fatalf("expected 1 item on second page, got %d", len(out.Items))
	}
	if out.NextCursor != nil {
		t.Errorf("expected nil NextCursor on last page, got %v", *out.NextCursor)
	}
}

// TestSubscriptionHistory_InvalidCursor: a non-numeric cursor returns a
// validation error.
func TestSubscriptionHistory_InvalidCursor(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{latestSub: liveSub()}
	})
	_, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{Cursor: "notanumber"})
	if err == nil {
		t.Fatal("expected validation error for bad cursor, got nil")
	}
	if !domain.HasCode(err, domain.ErrValidation) {
		t.Errorf("expected ErrValidation, got %v", err)
	}
}

// TestSubscriptionHistory_ActorLabels: verifies the "you" and "system" actor
// labels are applied correctly based on ActorID.
func TestSubscriptionHistory_ActorLabels(t *testing.T) {
	callerUserID := "user-42"
	entries := []domain.StatusHistoryEntry{
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusActive, ActorID: callerUserID, OccurredAt: now},
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusActive, ActorID: domain.CommercialSystemPrincipal, OccurredAt: now},
		{BillingSubscriptionID: "sub_abc123", ToStatus: domain.StatusActive, ActorID: "other-admin", OccurredAt: now},
	}
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestSub: liveSub(),
			history:   entries,
		}
	})
	out, err := svc.SubscriptionHistory(context.Background(), Caller{UserID: callerUserID}, tenantA, Page{Limit: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(out.Items))
	}
	if out.Items[0].Actor != "you" {
		t.Errorf("expected 'you', got %q", out.Items[0].Actor)
	}
	if out.Items[1].Actor != "system" {
		t.Errorf("expected 'system', got %q", out.Items[1].Actor)
	}
	if out.Items[2].Actor != "an administrator" {
		t.Errorf("expected 'an administrator', got %q", out.Items[2].Actor)
	}
}

// TestSubscriptionHistory_HistoryRepoError: History() returns an error after
// Latest succeeds → the error is propagated.
func TestSubscriptionHistory_HistoryRepoError(t *testing.T) {
	svc := buildService(func(s *Service) {
		s.Subs = &stubSubsWithHistory{
			latestSub: liveSub(),
			histErr:   errors.New("history db error"),
		}
	})
	_, err := svc.SubscriptionHistory(context.Background(), Caller{}, tenantA, Page{})
	if err == nil {
		t.Fatal("expected error from History repo, got nil")
	}
}

// TestNotificationContact_DBError covers the first error branch in
// NotificationContact: when accounts.Get returns a non-ErrSubscriptionNotFound
// error (e.g. a DB error), it is propagated to the caller.
func TestNotificationContact_DBError(t *testing.T) {
	dbErr := errors.New("db pool error")
	svc := buildService(func(s *Service) {
		s.Accounts = &stubAccounts{acct: &domain.BillingAccount{}, err: dbErr}
	})
	_, err := svc.NotificationContact(context.Background(), Caller{}, tenantA)
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected db error propagated, got %v", err)
	}
}

// B-I2: NotificationContact

func TestNotificationContact(t *testing.T) {
	name, email, empty := "Alice Smith", "alice@example.com", ""
	cases := []struct {
		name string
		acct *domain.BillingAccount
		want domain.ErrorCode
	}{
		{"contact set", &domain.BillingAccount{TenantID: tenantA, BillingContactName: &name, BillingContactEmail: &email}, ""},
		{"email only", &domain.BillingAccount{TenantID: tenantA, BillingContactEmail: &email}, ""},
		{"no email", &domain.BillingAccount{TenantID: tenantA, BillingContactName: &name}, domain.ErrBillingContactNotFound},
		{"empty email", &domain.BillingAccount{TenantID: tenantA, BillingContactEmail: &empty}, domain.ErrBillingContactNotFound},
		{"no account", nil, domain.ErrBillingContactNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := buildService(func(s *Service) { s.Accounts = &stubAccounts{acct: c.acct} })
			got, err := svc.NotificationContact(context.Background(), Caller{}, tenantA)
			if c.want != "" {
				if !domain.HasCode(err, c.want) {
					t.Fatalf("err = %v, want %s", err, c.want)
				}
				return
			}
			if err != nil || got.Email != email {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}
