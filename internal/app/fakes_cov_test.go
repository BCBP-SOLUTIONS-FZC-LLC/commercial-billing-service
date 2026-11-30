package app

import (
	"context"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// buildService constructs a *Service with every field populated by a stub
// that compiles and satisfies the interface but panics on unexpected calls.
// Pass option funcs to override individual fields for a specific test.
func buildService(opts ...func(*Service)) *Service {
	s := &Service{
		Tx:            &fakeSysTx{},
		SysTx:         &fakeSysTx{},
		Lock:          &fakeLock{},
		Accounts:      &stubAccounts{},
		Subs:          &stubSubs{},
		Prices:        &stubPrices{},
		Checkouts:     &stubCheckouts{},
		Invoices:      &stubInvoices{},
		Changes:       &stubChanges{},
		Previews:      &stubPreviews{},
		SeatPurchases: &stubSeatPurchases{},
		Schedules:     &stubSchedules{},
		FollowUps:     &stubFollowUps{},
		Addons:        &stubAddons{},
		Money:         &stubMoney{},
		Admin:         &stubAdmin{},
		Recon:         &stubRecon{},
		Reports:       &stubReports{},
		Ledger:        &stubLedgerReader{},
		LedgerStore:   &stubLedgerStore{},
		Entitlements:  &stubEntitlements{},
		Sagas:         &stubSagas{},
		Emissions:     &fakeEmissions{finished: map[string]*string{}},
		Jobs:          &stubJobs{},
		Customers:     &stubCustomers{},
		Metrics:       port.NopMetrics{},
		Providers:     &stubRegistry{},
		Core:          &stubCore{},
		RP:            &stubRP{},
		Events:        &fakeEnqueuer{},
		Audit:         &stubAudit{},
		Settings:      Settings{DefaultCurrency: "USD", NewAccountProvider: "manual"},
		Now:           func() time.Time { return now },
		Log:           &capturingLog{},
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// ---------------------------------------------------------------------------
// fakeSysTx implements both port.TxRunner and port.SystemTxRunner.
// (Do NOT name this fakeTx — that name is taken by webhook_processor_test.go.)
// ---------------------------------------------------------------------------

type fakeSysTx struct{ tenants []string }

func (f *fakeSysTx) RunInTenantTx(ctx context.Context, tenant string, fn func(context.Context) error) error {
	f.tenants = append(f.tenants, tenant)
	return fn(ctx)
}

func (f *fakeSysTx) RunInSystemTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// ---------------------------------------------------------------------------
// stubAccounts — port.AccountRepo
// ---------------------------------------------------------------------------

type stubAccounts struct {
	port.AccountRepo
	acct *domain.BillingAccount
	err  error
}

func (s *stubAccounts) Create(_ context.Context, _ domain.BillingAccount) error { return s.err }

func (s *stubAccounts) Get(_ context.Context, _ string) (domain.BillingAccount, error) {
	if s.acct != nil {
		return *s.acct, s.err
	}
	return domain.BillingAccount{}, domain.NewError(domain.ErrSubscriptionNotFound, "no account")
}

func (s *stubAccounts) SetDefaultPM(_ context.Context, _ string, _ bool) error { return s.err }

func (s *stubAccounts) MinimiseContact(_ context.Context, _ string, _ time.Time) error { return s.err }

func (s *stubAccounts) ReturnToTrial(_ context.Context, _ string, _ time.Time) error { return s.err }

// ---------------------------------------------------------------------------
// stubSubs — port.SubscriptionRepo (extends the existing fakeSubs by adding
// the methods that tests outside lifecycle_consumer_test.go need).
// We define a *separate* stubSubs here (fakeSubs is already defined there).
// ---------------------------------------------------------------------------

type stubSubs struct {
	port.SubscriptionRepo
	sub  *domain.Subscription
	item domain.SubscriptionItem
	err  error
}

func (s *stubSubs) Live(_ context.Context, _ string) (domain.Subscription, bool, error) {
	if s.sub == nil {
		return domain.Subscription{}, false, s.err
	}
	return *s.sub, true, s.err
}

func (s *stubSubs) Get(_ context.Context, _ string) (domain.Subscription, error) {
	if s.sub == nil {
		return domain.Subscription{}, domain.NewError(domain.ErrSubscriptionNotFound, "not found")
	}
	return *s.sub, s.err
}

func (s *stubSubs) Item(_ context.Context, _ string) (domain.SubscriptionItem, error) {
	return s.item, s.err
}

func (s *stubSubs) AppendHistory(_ context.Context, _ domain.StatusHistoryEntry) error { return s.err }

// ---------------------------------------------------------------------------
// stubPrices — port.PriceRepo
// ---------------------------------------------------------------------------

type stubPrices struct {
	port.PriceRepo
	price domain.PlanPrice
	found bool
	err   error
}

func (s *stubPrices) PriceAt(_ context.Context, _ domain.PlanCode, _ domain.BillingInterval, _, _ string, _ time.Time) (domain.PlanPrice, bool, error) {
	return s.price, s.found, s.err
}

func (s *stubPrices) Get(_ context.Context, _ string) (domain.PlanPrice, error) {
	return s.price, s.err
}

// ---------------------------------------------------------------------------
// stubCheckouts — port.CheckoutRepo
// ---------------------------------------------------------------------------

type stubCheckouts struct {
	port.CheckoutRepo
	session domain.CheckoutSession
	found   bool
	err     error
}

func (s *stubCheckouts) Insert(_ context.Context, _ domain.CheckoutSession) error { return s.err }

func (s *stubCheckouts) Open(_ context.Context, _, _ string) (domain.CheckoutSession, bool, error) {
	return s.session, s.found, s.err
}

func (s *stubCheckouts) ByProviderSession(_ context.Context, _ string) (domain.CheckoutSession, bool, error) {
	return s.session, s.found, s.err
}

func (s *stubCheckouts) SetProviderSession(_ context.Context, _, _ string, _ time.Time) error {
	return s.err
}

func (s *stubCheckouts) SetStatus(_ context.Context, _, _ string) error { return s.err }

func (s *stubCheckouts) ExpireAll(_ context.Context, _ string) error { return s.err }

func (s *stubCheckouts) MarkDefaultApplied(_ context.Context, _ string) error { return s.err }

func (s *stubCheckouts) GetSession(_ context.Context, _ string) (domain.CheckoutSession, bool, error) {
	return s.session, s.found, s.err
}

// ---------------------------------------------------------------------------
// stubInvoices — port.InvoiceRepo
// ---------------------------------------------------------------------------

type stubInvoices struct {
	port.InvoiceRepo
	invoice domain.Invoice
	found   bool
	err     error
}

func (s *stubInvoices) Mirror(_ context.Context, _, _ string, _ port.InvoiceView, _ time.Time) (string, error) {
	return "", s.err
}

func (s *stubInvoices) Link(_ context.Context, _, _, _, _ string) error { return s.err }

func (s *stubInvoices) OldestOpen(_ context.Context, _, _ string) (string, error) {
	return "", s.err
}

func (s *stubInvoices) Get(_ context.Context, _ string) (domain.Invoice, bool, error) {
	return s.invoice, s.found, s.err
}

func (s *stubInvoices) SetHeld(_ context.Context, _ string) error { return s.err }

func (s *stubInvoices) Dispose(_ context.Context, _, _, _, _ string, _ time.Time, _ string) error {
	return s.err
}

func (s *stubInvoices) List(_ context.Context, _, _, _, _ string, _ bool, _ int) ([]port.InvoiceRow, error) {
	return nil, s.err
}

func (s *stubInvoices) ByProvider(_ context.Context, _, _ string) (domain.Invoice, bool, error) {
	return s.invoice, s.found, s.err
}

func (s *stubInvoices) ConversionInvoice(_ context.Context, _ string) (domain.Invoice, bool, error) {
	return s.invoice, s.found, s.err
}

func (s *stubInvoices) AddRefunded(_ context.Context, _ string, _ int64) error { return s.err }

// ---------------------------------------------------------------------------
// stubChanges — port.PlanChangeRepo
// ---------------------------------------------------------------------------

type stubChanges struct {
	port.PlanChangeRepo
	change domain.PlanChangeRequest
	found  bool
	err    error
}

func (s *stubChanges) Insert(_ context.Context, _ domain.PlanChangeRequest) error { return s.err }

func (s *stubChanges) Open(_ context.Context, _ string) (domain.PlanChangeRequest, bool, error) {
	return s.change, s.found, s.err
}

func (s *stubChanges) Get(_ context.Context, _, _ string) (domain.PlanChangeRequest, bool, error) {
	return s.change, s.found, s.err
}

func (s *stubChanges) ByProviderInvoice(_ context.Context, _, _ string) (domain.PlanChangeRequest, bool, error) {
	return s.change, s.found, s.err
}

func (s *stubChanges) Update(_ context.Context, _ domain.PlanChangeRequest) error { return s.err }

func (s *stubChanges) DueDowngrades(_ context.Context, _ time.Time, _ int) ([]domain.PlanChangeRequest, error) {
	return nil, s.err
}

// ---------------------------------------------------------------------------
// stubPreviews — port.PreviewRepo
// ---------------------------------------------------------------------------

type stubPreviews struct {
	port.PreviewRepo
	body      []byte
	expiresAt time.Time
	found     bool
	err       error
}

func (s *stubPreviews) Save(_ context.Context, _, _ string, _ []byte, _ time.Time) error {
	return s.err
}

func (s *stubPreviews) Load(_ context.Context, _, _ string) ([]byte, time.Time, bool, error) {
	return s.body, s.expiresAt, s.found, s.err
}

// ---------------------------------------------------------------------------
// stubSeatPurchases — port.SeatPurchaseRepo
// ---------------------------------------------------------------------------

type stubSeatPurchases struct {
	port.SeatPurchaseRepo
	purchase domain.SeatPurchase
	found    bool
	err      error
}

func (s *stubSeatPurchases) Insert(_ context.Context, _ domain.SeatPurchase) error { return s.err }

func (s *stubSeatPurchases) Get(_ context.Context, _ string) (domain.SeatPurchase, bool, error) {
	return s.purchase, s.found, s.err
}

func (s *stubSeatPurchases) Open(_ context.Context, _ string) (domain.SeatPurchase, bool, error) {
	return s.purchase, s.found, s.err
}

func (s *stubSeatPurchases) ByProviderInvoice(_ context.Context, _, _ string) (domain.SeatPurchase, bool, error) {
	return s.purchase, s.found, s.err
}

func (s *stubSeatPurchases) List(_ context.Context, _, _ string, _ int) ([]domain.SeatPurchase, error) {
	return nil, s.err
}

func (s *stubSeatPurchases) Update(_ context.Context, _ domain.SeatPurchase) error { return s.err }

// ---------------------------------------------------------------------------
// stubSchedules — port.ScheduleRepo
// ---------------------------------------------------------------------------

type stubSchedules struct {
	port.ScheduleRepo
	schedule domain.SeatChangeSchedule
	found    bool
	err      error
}

func (s *stubSchedules) Insert(_ context.Context, _ domain.SeatChangeSchedule) error { return s.err }

func (s *stubSchedules) Open(_ context.Context, _ string) (domain.SeatChangeSchedule, bool, error) {
	return s.schedule, s.found, s.err
}

func (s *stubSchedules) Latest(_ context.Context, _ string) (domain.SeatChangeSchedule, bool, error) {
	return s.schedule, s.found, s.err
}

func (s *stubSchedules) Get(_ context.Context, _ string) (domain.SeatChangeSchedule, bool, error) {
	return s.schedule, s.found, s.err
}

func (s *stubSchedules) Update(_ context.Context, _ domain.SeatChangeSchedule) error { return s.err }

func (s *stubSchedules) Due(_ context.Context, _ time.Time, _ int) ([]domain.SeatChangeSchedule, error) {
	return nil, s.err
}

// ---------------------------------------------------------------------------
// stubFollowUps — port.FollowUpRepo
// ---------------------------------------------------------------------------

type stubFollowUps struct {
	port.FollowUpRepo
	followUps []port.FollowUp
	err       error
}

func (s *stubFollowUps) Due(_ context.Context, _ bool, _ int) ([]port.FollowUp, error) {
	return s.followUps, s.err
}

// ---------------------------------------------------------------------------
// stubAddons — port.AddonRepo (which embeds port.TrialCapRepo)
// ---------------------------------------------------------------------------

type stubAddons struct {
	port.AddonRepo
	packs    []domain.TokenPack
	purchase domain.QuotaAddonPurchase
	found    bool
	cap      *domain.TrialAddonCap
	err      error
}

func (a *stubAddons) ActivePacks(_ context.Context, _, _ string, _ time.Time) ([]domain.TokenPack, error) {
	return a.packs, a.err
}

func (a *stubAddons) Insert(_ context.Context, _ domain.QuotaAddonPurchase) error { return a.err }

func (a *stubAddons) Get(_ context.Context, _ string) (domain.QuotaAddonPurchase, bool, error) {
	return a.purchase, a.found, a.err
}

func (a *stubAddons) ByProviderInvoice(_ context.Context, _, _ string) (domain.QuotaAddonPurchase, bool, error) {
	return a.purchase, a.found, a.err
}

func (a *stubAddons) ByIdempotencyKey(_ context.Context, _, _ string) (domain.QuotaAddonPurchase, bool, error) {
	return a.purchase, a.found, a.err
}

func (a *stubAddons) List(_ context.Context, _, _ string, _ int) ([]domain.QuotaAddonPurchase, error) {
	return nil, a.err
}

func (a *stubAddons) Update(_ context.Context, _ domain.QuotaAddonPurchase) error { return a.err }

func (a *stubAddons) ConfirmedTokensSince(_ context.Context, _, _ string, _ time.Time) (int64, error) {
	return 0, a.err
}

func (a *stubAddons) TrialUsage(_ context.Context, _ string) (domain.TrialAddonUsage, error) {
	return domain.TrialAddonUsage{}, a.err
}

func (a *stubAddons) TrialCap(_ context.Context, _ string) (domain.TrialAddonCap, bool, error) {
	if a.cap == nil {
		return domain.TrialAddonCap{}, false, a.err
	}
	return *a.cap, true, a.err
}

func (a *stubAddons) UpsertTrialCap(_ context.Context, c domain.TrialAddonCap, _ int64) (domain.TrialAddonCap, error) {
	return c, a.err
}

func (a *stubAddons) DeleteTrialCap(_ context.Context, _ string) error { return a.err }

func (a *stubAddons) AppendTrialCapChange(_ context.Context, _ domain.TrialCapChange) error {
	return a.err
}

// ---------------------------------------------------------------------------
// stubMoney — port.MoneyRepo
// ---------------------------------------------------------------------------

type stubMoney struct {
	port.MoneyRepo
	adj     domain.Adjustment
	refund  domain.Refund
	dispute domain.Dispute
	found   bool
	err     error
}

func (s *stubMoney) InsertAdjustment(_ context.Context, _ domain.Adjustment) error { return s.err }

func (s *stubMoney) SetAdjustmentRef(_ context.Context, _, _ string) error { return s.err }

func (s *stubMoney) AdjustmentByKey(_ context.Context, _, _ string) (domain.Adjustment, bool, error) {
	return s.adj, s.found, s.err
}

func (s *stubMoney) InsertRefund(_ context.Context, _ domain.Refund) error { return s.err }

func (s *stubMoney) RefundByKey(_ context.Context, _, _ string) (domain.Refund, bool, error) {
	return s.refund, s.found, s.err
}

func (s *stubMoney) RefundByProvider(_ context.Context, _ string) (domain.Refund, bool, error) {
	return s.refund, s.found, s.err
}

func (s *stubMoney) RefundsForInvoice(_ context.Context, _ string) ([]domain.Refund, error) {
	return nil, s.err
}

func (s *stubMoney) UpdateRefund(_ context.Context, _ domain.Refund) error { return s.err }

func (s *stubMoney) UpsertDispute(_ context.Context, d domain.Dispute) (domain.Dispute, error) {
	return d, s.err
}

func (s *stubMoney) Dispute(_ context.Context, _ string) (domain.Dispute, bool, error) {
	return s.dispute, s.found, s.err
}

func (s *stubMoney) DecideDispute(_ context.Context, _, _, _ string) error { return s.err }

func (s *stubMoney) Disputes(_ context.Context, _ string) ([]domain.Dispute, error) {
	return nil, s.err
}

// ---------------------------------------------------------------------------
// stubAdmin — port.AdminRepo
// ---------------------------------------------------------------------------

type stubAdmin struct {
	port.AdminRepo
	price domain.PlanPrice
	cert  domain.Certification
	found bool
	err   error
}

func (s *stubAdmin) AddPlanPrice(_ context.Context, p domain.PlanPrice) (domain.PlanPrice, error) {
	return p, s.err
}

func (s *stubAdmin) AddTokenPack(_ context.Context, _ domain.TokenPack, _, _ string) error {
	return s.err
}

func (s *stubAdmin) ReplayLedger(_ context.Context, _, _, _ string) (bool, error) {
	return s.found, s.err
}

func (s *stubAdmin) InsertCertification(_ context.Context, _ port.CertificationRun) (domain.Certification, error) {
	return s.cert, s.err
}

func (s *stubAdmin) Certification(_ context.Context, _ string) (domain.Certification, bool, error) {
	return s.cert, s.found, s.err
}

func (s *stubAdmin) ReviewCertification(_ context.Context, _ string, _ domain.CertificationStatus, _, _ string, _ time.Time) (domain.Certification, error) {
	return s.cert, s.err
}

func (s *stubAdmin) RevokeCertification(_ context.Context, _, _, _ string, _ time.Time) (domain.Certification, error) {
	return s.cert, s.err
}

// ---------------------------------------------------------------------------
// stubRecon — port.ReconRepo
// ---------------------------------------------------------------------------

type stubRecon struct {
	port.ReconRepo
	run      port.ReconRun
	findings []port.ReconFinding
	found    bool
	err      error
}

func (s *stubRecon) Queue(_ context.Context, _ port.ReconRun) error { return s.err }

func (s *stubRecon) Claim(_ context.Context, _ string) (port.ReconRun, bool, error) {
	return s.run, s.found, s.err
}

func (s *stubRecon) AddFinding(_ context.Context, _ string, _ port.ReconFinding) error { return s.err }

func (s *stubRecon) Finish(_ context.Context, _, _ string, _ map[string]int, _ *string) error {
	return s.err
}

func (s *stubRecon) Get(_ context.Context, _ string) (port.ReconRun, []port.ReconFinding, bool, error) {
	return s.run, s.findings, s.found, s.err
}

func (s *stubRecon) BillingSubscriptions(_ context.Context, _ string) (map[string]port.ReconSubscription, error) {
	return nil, s.err
}

func (s *stubRecon) KnownIDs(_ context.Context, _, _ string, _ []string) (map[string]bool, error) {
	return nil, s.err
}

func (s *stubRecon) InvoiceMirrors(_ context.Context, _ string, _ []string) (map[string]port.ReconInvoice, error) {
	return nil, s.err
}

func (s *stubRecon) UnknownCustomerEvents(_ context.Context, _ string, _, _ time.Time) ([]string, error) {
	return nil, s.err
}

// ---------------------------------------------------------------------------
// stubReports — port.ReportRepo
// ---------------------------------------------------------------------------

type stubReports struct {
	port.ReportRepo
	rows   []domain.TrialAddonReportRow
	report domain.TrialAddonReport
	exists bool
	saved  bool
	found  bool
	err    error
}

func (s *stubReports) TrialAddonActivity(_ context.Context, _, _ time.Time) ([]domain.TrialAddonReportRow, error) {
	return s.rows, s.err
}

func (s *stubReports) TrialAddonReportExists(_ context.Context, _ time.Time) (bool, error) {
	return s.exists, s.err
}

func (s *stubReports) SaveTrialAddonReport(_ context.Context, _ domain.TrialAddonReport) (bool, error) {
	return s.saved, s.err
}

func (s *stubReports) TrialAddonReport(_ context.Context, _ time.Time) (domain.TrialAddonReport, bool, error) {
	return s.report, s.found, s.err
}

// ---------------------------------------------------------------------------
// stubLedgerReader — port.LedgerReader
// ---------------------------------------------------------------------------

type stubLedgerReader struct {
	excerpts []port.LedgerExcerpt
	err      error
}

func (s *stubLedgerReader) Excerpt(_ context.Context, _ string, _ int) ([]port.LedgerExcerpt, error) {
	return s.excerpts, s.err
}

// ---------------------------------------------------------------------------
// stubLedgerStore — port.LedgerRepo
// ---------------------------------------------------------------------------

type stubLedgerStore struct {
	port.LedgerRepo
	entry   domain.LedgerEntry
	entries []domain.LedgerEntry
	found   bool
	err     error
}

func (s *stubLedgerStore) Insert(_ context.Context, _ domain.LedgerEntry) (bool, error) {
	return s.found, s.err
}

func (s *stubLedgerStore) Get(_ context.Context, _, _ string) (domain.LedgerEntry, error) {
	return s.entry, s.err
}

func (s *stubLedgerStore) Claim(_ context.Context, _ int, _ time.Duration) ([]domain.LedgerEntry, error) {
	return s.entries, s.err
}

func (s *stubLedgerStore) Finish(_ context.Context, _, _ string, _ domain.LedgerStatus, _ string, _ *time.Time) error {
	return s.err
}

func (s *stubLedgerStore) Defer(_ context.Context, _, _, _ string, _ time.Time) error { return s.err }

// ---------------------------------------------------------------------------
// stubSagas — port.SagaRepo
// ---------------------------------------------------------------------------

type stubSagas struct {
	port.SagaRepo
	saga  domain.ConversionSaga
	refs  []port.SagaRef
	found bool
	err   error
}

func (s *stubSagas) Insert(_ context.Context, _ domain.ConversionSaga) error { return s.err }

func (s *stubSagas) BySubscription(_ context.Context, _ string) (domain.ConversionSaga, bool, error) {
	return s.saga, s.found, s.err
}

func (s *stubSagas) Get(_ context.Context, _ string) (domain.ConversionSaga, bool, error) {
	return s.saga, s.found, s.err
}

func (s *stubSagas) Update(_ context.Context, _ domain.ConversionSaga) error { return s.err }

func (s *stubSagas) Due(_ context.Context, _ time.Time, _ int) ([]port.SagaRef, error) {
	return s.refs, s.err
}

// ---------------------------------------------------------------------------
// stubJobs — port.JobRepo
// ---------------------------------------------------------------------------

type stubJobs struct {
	port.JobRepo
	refs     []port.SagaRef
	overdue  int
	stale    []port.StaleWork
	liveSubs []port.LiveSubscription
	pii      []port.PIICandidate
	tenants  []string
	pruned   int64
	resyncs  int
	alerted  bool
	err      error
}

func (s *stubJobs) OverdueSagas(_ context.Context, _ time.Time) ([]port.SagaRef, int, error) {
	return s.refs, s.overdue, s.err
}

func (s *stubJobs) MarkSagaAlerted(_ context.Context, _ string) (bool, error) {
	return s.alerted, s.err
}

func (s *stubJobs) StaleWork(_ context.Context, _, _, _ time.Time, _ int) ([]port.StaleWork, error) {
	return s.stale, s.err
}

func (s *stubJobs) LiveSubscriptions(_ context.Context, _ string, _ int) ([]port.LiveSubscription, error) {
	return s.liveSubs, s.err
}

func (s *stubJobs) RecentResyncs(_ context.Context, _ string, _ time.Time) (int, error) {
	return s.resyncs, s.err
}

func (s *stubJobs) PIICandidates(_ context.Context, _, _ time.Time, _ int) ([]port.PIICandidate, error) {
	return s.pii, s.err
}

func (s *stubJobs) ExpiredIdempotencyTenants(_ context.Context, _ time.Time, _ int) ([]string, error) {
	return s.tenants, s.err
}

func (s *stubJobs) PruneIdempotency(_ context.Context, _ time.Time) (int64, error) {
	return s.pruned, s.err
}

// ---------------------------------------------------------------------------
// stubCustomers — port.SystemReader
// ---------------------------------------------------------------------------

type stubCustomers struct {
	tenantID string
	found    bool
	err      error
}

func (s *stubCustomers) TenantForCustomer(_ context.Context, _, _ string) (string, bool, error) {
	return s.tenantID, s.found, s.err
}

// ---------------------------------------------------------------------------
// stubEntitlements — port.EntitlementsReader
// ---------------------------------------------------------------------------

type stubEntitlements struct {
	quota port.TokenQuota
	err   error
}

func (e *stubEntitlements) TokenQuota(_ context.Context, _ string) (port.TokenQuota, error) {
	return e.quota, e.err
}

// ---------------------------------------------------------------------------
// stubRegistry — ProviderRegistry (port.ProviderLookup + ForNewAccount)
// ---------------------------------------------------------------------------

type stubRegistry struct {
	prov port.PaymentProvider
	err  error
}

func (r *stubRegistry) Loaded(name string) (port.PaymentProvider, bool) {
	if r.prov != nil {
		return r.prov, true
	}
	return nil, false
}

func (r *stubRegistry) ForNewAccount(_ string) (port.PaymentProvider, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.prov != nil {
		return r.prov, nil
	}
	return nil, domain.NewError(domain.ErrProviderNotEnabled, "no provider configured")
}

// ---------------------------------------------------------------------------
// stubCore — port.CoreClient
// ---------------------------------------------------------------------------

type stubCore struct {
	usage port.SeatUsage
	check port.PlanChangeCheck
	err   error
}

func (c *stubCore) SeatUsage(_ context.Context, _ string) (port.SeatUsage, error) {
	return c.usage, c.err
}

func (c *stubCore) PlanChangeCheck(_ context.Context, _ string, _ domain.PlanCode) (port.PlanChangeCheck, error) {
	return c.check, c.err
}

// ---------------------------------------------------------------------------
// stubRP — port.RealmProvisionerClient
// ---------------------------------------------------------------------------

type stubRP struct {
	answer domain.RP3Answer
	realm  port.RealmView
	err    error
}

func (r *stubRP) Convert(_ context.Context, _ string, _ port.ConvertRequest, _ string) domain.RP3Answer {
	return r.answer
}

func (r *stubRP) RevertConversion(_ context.Context, _, _, _ string) domain.RP3Answer {
	return r.answer
}

func (r *stubRP) Realm(_ context.Context, _ string) (port.RealmView, error) {
	return r.realm, r.err
}

// ---------------------------------------------------------------------------
// stubAudit — port.AuditWriter
// ---------------------------------------------------------------------------

type stubAudit struct{ wrote []port.AuditEntry }

func (a *stubAudit) Write(_ context.Context, e port.AuditEntry) error {
	a.wrote = append(a.wrote, e)
	return nil
}
