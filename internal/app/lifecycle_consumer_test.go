package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

type fakeInbox struct {
	seen map[string]bool
	runs int
}

func (f *fakeInbox) RunOnce(ctx context.Context, consumer, id, _, _ string, fn func(context.Context) error) error {
	if f.seen[consumer+id] {
		return nil
	}
	f.runs++
	if err := fn(ctx); err != nil {
		return err
	}
	f.seen[consumer+id] = true
	return nil
}

type fakeLock struct{ locked []string }

func (f *fakeLock) LockTenant(_ context.Context, t string) error {
	f.locked = append(f.locked, t)
	return nil
}

type fakeAccounts struct {
	acct    *domain.BillingAccount
	applied []domain.LifecycleChange
}

func (f *fakeAccounts) AccountForUpdate(context.Context, string) (domain.BillingAccount, bool, error) {
	if f.acct == nil {
		return domain.BillingAccount{}, false, nil
	}
	return *f.acct, true, nil
}

func (f *fakeAccounts) ApplyLifecycle(_ context.Context, _ string, c domain.LifecycleChange) error {
	f.applied = append(f.applied, c)
	f.acct.IAMLifecycle, f.acct.IAMLastEventAt = c.To, &c.EventAt
	return nil
}

type fakeSubs struct {
	port.SubscriptionRepo
	sub  *domain.Subscription
	item domain.SubscriptionItem
}

func (f *fakeSubs) Live(context.Context, string) (domain.Subscription, bool, error) {
	if f.sub == nil {
		return domain.Subscription{}, false, nil
	}
	return *f.sub, true, nil
}

func (f *fakeSubs) Get(_ context.Context, id string) (domain.Subscription, error) {
	if f.sub == nil || f.sub.BillingSubscriptionID != id {
		return domain.Subscription{}, domain.NewError(domain.ErrSubscriptionNotFound, "nope")
	}
	return *f.sub, nil
}

func (f *fakeSubs) Item(context.Context, string) (domain.SubscriptionItem, error) { return f.item, nil }

type capturingLog struct{ msgs []string }

func (l *capturingLog) Debug(string, map[string]any)    {}
func (l *capturingLog) Info(m string, _ map[string]any) { l.msgs = append(l.msgs, m) }
func (l *capturingLog) Warn(m string, _ map[string]any) { l.msgs = append(l.msgs, m) }
func (l *capturingLog) Error(m string, _ map[string]any) {
	l.msgs = append(l.msgs, m)
}

const tenantA = "3fa85f64-5717-4562-b3fc-2c963f66afa6"

func newLifecycle(acct *domain.BillingAccount, subs *fakeSubs) (*LifecycleConsumer, *fakeAccounts, *fakeInbox, *capturingLog) {
	acc := &fakeAccounts{acct: acct}
	in := &fakeInbox{seen: map[string]bool{}}
	log := &capturingLog{}
	c := &LifecycleConsumer{Inbox: in, Lock: &fakeLock{}, Accounts: acc, MaxSkew: 300 * time.Second,
		Now: func() time.Time { return now }, Log: log}
	if subs != nil {
		c.Subs = subs
	}
	return c, acc, in, log
}

func ev(id, typ string, at time.Time) TenantLifecycleEvent {
	return TenantLifecycleEvent{EventID: id, Type: typ, Time: at, TenantID: tenantA}
}

// BIL-EVT-3: last writer wins on envelope time; equal is stale; offboarded
// is terminal; a future time beyond the skew is a poison pill.
func TestBIL_EVT_3_LifecycleRecency(t *testing.T) {
	ctx := context.Background()
	c, acc, _, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleActive}, nil)

	t1 := now.Add(-10 * time.Minute)
	sus := ev("e1", EventTenantSuspended, t1)
	sus.Source = domain.SuspensionOperator
	if err := c.Handle(ctx, sus); err != nil {
		t.Fatal(err)
	}
	if acc.acct.IAMLifecycle != domain.LifecycleSuspended || *acc.applied[0].SuspensionSource != "operator" {
		t.Fatalf("suspend: %+v", acc.applied)
	}
	// Older and equal-time events are skipped.
	for _, at := range []time.Time{t1.Add(-time.Second), t1} {
		if err := c.Handle(ctx, ev("old"+at.String(), EventTenantReactivated, at)); err != nil {
			t.Fatal(err)
		}
	}
	if len(acc.applied) != 1 {
		t.Fatalf("stale events applied: %+v", acc.applied)
	}
	// Newer reactivation applies and clears the source.
	if err := c.Handle(ctx, ev("e2", EventTenantReactivated, t1.Add(time.Second))); err != nil {
		t.Fatal(err)
	}
	if last := acc.applied[len(acc.applied)-1]; last.To != domain.LifecycleActive || last.SuspensionSource != nil {
		t.Fatalf("reactivate: %+v", last)
	}
	// Offboarded is terminal, even for a newer event.
	off := ev("e3", EventTenantOffboarded, t1.Add(2*time.Second))
	off.OffboardedAt = t1.Add(2 * time.Second)
	if err := c.Handle(ctx, off); err != nil {
		t.Fatal(err)
	}
	if last := acc.applied[len(acc.applied)-1]; last.To != domain.LifecycleOffboarded || last.ClosedAt == nil || !last.ClosedAt.Equal(off.OffboardedAt) {
		t.Fatalf("offboard: %+v", last)
	}
	n := len(acc.applied)
	if err := c.Handle(ctx, ev("e4", EventTenantReactivated, now)); err != nil || len(acc.applied) != n {
		t.Fatalf("event after offboarded applied: %v %d", err, len(acc.applied))
	}
	// Future-time clamp: 301 s ahead → poison pill; 299 s ahead is fine.
	if err := c.Handle(ctx, ev("e5", EventTenantSuspended, now.Add(301*time.Second))); !errors.Is(err, ErrFutureTime) {
		t.Fatalf("future: %v", err)
	}
	c2, acc2, _, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleActive}, nil)
	s := ev("e6", EventTenantSuspended, now.Add(299*time.Second))
	s.Source = domain.SuspensionOperator
	if err := c2.Handle(ctx, s); err != nil || len(acc2.applied) != 1 {
		t.Fatalf("within skew: %v %+v", err, acc2.applied)
	}
}

func TestLifecycleConsumerEdges(t *testing.T) {
	ctx := context.Background()
	// Exactly once per event id.
	c, acc, in, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleTrial}, nil)
	e := ev("dup", EventTenantConverted, now.Add(-time.Minute))
	for range 2 {
		if err := c.Handle(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if in.runs != 1 || len(acc.applied) != 1 || acc.applied[0].To != domain.LifecycleActive {
		t.Fatalf("dedup: runs=%d %+v", in.runs, acc.applied)
	}
	// No account (trial tenant): acknowledged, nothing written.
	c, acc, _, log := newLifecycle(nil, nil)
	if err := c.Handle(ctx, ev("x", EventTenantSuspended, now)); err != nil || len(acc.applied) != 0 || len(log.msgs) != 1 {
		t.Fatalf("no account: %v %+v %v", err, acc.applied, log.msgs)
	}
	// Unsupported type.
	if err := c.Handle(ctx, ev("y", "TrialStarted", now)); !errors.Is(err, ErrUnsupportedEvent) {
		t.Fatalf("unsupported: %v", err)
	}
	// Billing lapse while Billing is not cancelled → SEV-3 mismatch logged.
	subs := &fakeSubs{sub: &domain.Subscription{BillingSubscriptionID: "s1", Status: domain.StatusActive}}
	c, _, _, log = newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleActive}, subs)
	lapse := ev("z", EventTenantSuspended, now)
	lapse.Source = domain.SuspensionBillingLapse
	if err := c.Handle(ctx, lapse); err != nil {
		t.Fatal(err)
	}
	if len(log.msgs) != 1 || log.msgs[0][:19] != "lifecycle_mismatch:" {
		t.Fatalf("mismatch: %v", log.msgs)
	}
}

type fakeConversions struct{ matched bool }

func (f fakeConversions) ConfirmConversion(context.Context, TenantLifecycleEvent) (bool, error) {
	return f.matched, nil
}

// TenantConverted with no matching saga writes nothing (§7.1).
func TestConvertedWithoutSaga(t *testing.T) {
	c, acc, _, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleTrial}, nil)
	c.Conversions = fakeConversions{matched: false}
	if err := c.Handle(context.Background(), ev("c1", EventTenantConverted, now)); err != nil || len(acc.applied) != 0 {
		t.Fatalf("%v %+v", err, acc.applied)
	}
	c.Conversions = fakeConversions{matched: true}
	if err := c.Handle(context.Background(), ev("c2", EventTenantConverted, now)); err != nil || len(acc.applied) != 1 {
		t.Fatalf("%v %+v", err, acc.applied)
	}
}

// Review B-2 (rev 0.76): RP reactivates a trial with TrialReactivated, which
// Billing does not consume, so an operator suspension of a trial account
// (no subscription) is not applied: the account stays trial. A paid account,
// or a trial account with a live subscription, is suspended as before.
func TestTrialAccountSuspensionNotApplied(t *testing.T) {
	ctx := context.Background()
	c, acc, _, log := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleTrial}, &fakeSubs{})
	sus := ev("t1", EventTenantSuspended, now.Add(-time.Minute))
	sus.Source = domain.SuspensionOperator
	if err := c.Handle(ctx, sus); err != nil {
		t.Fatal(err)
	}
	if len(acc.applied) != 0 || acc.acct.IAMLifecycle != domain.LifecycleTrial {
		t.Fatalf("trial account suspended: %+v", acc.applied)
	}
	if len(log.msgs) == 0 {
		t.Fatal("skip not logged")
	}
	live := &domain.Subscription{BillingSubscriptionID: "s1", Status: domain.StatusActive}
	c2, acc2, _, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleTrial}, &fakeSubs{sub: live})
	if err := c2.Handle(ctx, sus); err != nil {
		t.Fatal(err)
	}
	if acc2.acct.IAMLifecycle != domain.LifecycleSuspended {
		t.Fatalf("with a live subscription the suspension applies: %s", acc2.acct.IAMLifecycle)
	}
}

// TestHandle_LockError covers the error return at line 92 of lifecycle_consumer.go:
// when LockTenant returns an error, Handle propagates it.
func TestHandle_LockError(t *testing.T) {
	lockErr := errors.New("lock timeout")
	c, _, _, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleActive}, nil)
	c.Lock = &failLock{err: lockErr}
	err := c.Handle(context.Background(), ev("e1", EventTenantSuspended, now.Add(-time.Minute)))
	if !errors.Is(err, lockErr) {
		t.Fatalf("expected lock error, got %v", err)
	}
}

type failLock struct{ err error }

func (f *failLock) LockTenant(_ context.Context, _ string) error { return f.err }

// TestHandle_AccountForUpdateError covers the error return at line 118: when
// AccountForUpdate returns a DB error, Handle propagates it.
func TestHandle_AccountForUpdateError(t *testing.T) {
	dbErr := errors.New("db error on AccountForUpdate")
	c, _, _, _ := newLifecycle(nil, nil)
	c.Accounts = &fakeAccountsWithUpdateErr{err: dbErr}
	err := c.Handle(context.Background(), ev("e2", EventTenantSuspended, now.Add(-time.Minute)))
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected db error, got %v", err)
	}
}

// fakeAccountsWithUpdateErr wraps fakeAccounts to make AccountForUpdate fail.
type fakeAccountsWithUpdateErr struct {
	fakeAccounts
	err error
}

func (f *fakeAccountsWithUpdateErr) AccountForUpdate(_ context.Context, _ string) (domain.BillingAccount, bool, error) {
	return domain.BillingAccount{}, false, f.err
}

// TestHandle_AccountNotFound covers the SkipNoAccount path at line 126: when
// AccountForUpdate returns found=false, the event is skipped (no error).
func TestHandle_AccountNotFound(t *testing.T) {
	c, _, _, log := newLifecycle(nil, nil)
	c.Accounts = &fakeAccountsNotFound{}
	err := c.Handle(context.Background(), ev("e3", EventTenantSuspended, now.Add(-time.Minute)))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(log.msgs) == 0 {
		t.Error("expected skip to be logged when account not found")
	}
}

// fakeAccountsNotFound always returns found=false from AccountForUpdate.
type fakeAccountsNotFound struct {
	fakeAccounts
}

func (f *fakeAccountsNotFound) AccountForUpdate(_ context.Context, _ string) (domain.BillingAccount, bool, error) {
	return domain.BillingAccount{}, false, nil
}

// TestHandle_ConversionsError covers line 97: TenantConverted event with
// Conversions returning an error propagates the error from Handle.
func TestHandle_ConversionsError(t *testing.T) {
	convErr := errors.New("conversion confirm error")
	c, _, _, _ := newLifecycle(&domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleActive}, nil)
	c.Conversions = &failConversions{err: convErr}
	err := c.Handle(context.Background(), ev("conv-err-1", EventTenantConverted, now.Add(-time.Minute)))
	if !errors.Is(err, convErr) {
		t.Fatalf("expected conversion error, got %v", err)
	}
}

type failConversions struct{ err error }

func (f *failConversions) ConfirmConversion(_ context.Context, _ TenantLifecycleEvent) (bool, error) {
	return false, f.err
}

// TestHandle_SubsLiveError covers line 118: TenantSuspended event where the
// account is a trial tenant and Subs.Live returns a DB error.
func TestHandle_SubsLiveError(t *testing.T) {
	subsErr := errors.New("subs live error")
	trialAcct := &domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleTrial}
	c, _, _, _ := newLifecycle(trialAcct, nil)
	c.Subs = &failLiveSubs{err: subsErr}
	sus := ev("subs-live-err-1", EventTenantSuspended, now.Add(-time.Minute))
	err := c.Handle(context.Background(), sus)
	if !errors.Is(err, subsErr) {
		t.Fatalf("expected subs live error, got %v", err)
	}
}

type failLiveSubs struct {
	port.SubscriptionRepo
	err error
}

func (f *failLiveSubs) Live(_ context.Context, _ string) (domain.Subscription, bool, error) {
	return domain.Subscription{}, false, f.err
}

// TestHandle_ApplyLifecycleError covers line 126: when Accounts.ApplyLifecycle
// fails, the error is propagated from Handle.
func TestHandle_ApplyLifecycleError(t *testing.T) {
	applyErr := errors.New("apply lifecycle error")
	activeAcct := &domain.BillingAccount{TenantID: tenantA, IAMLifecycle: domain.LifecycleActive}
	c, _, _, _ := newLifecycle(activeAcct, nil)
	c.Accounts = &fakeAccountsApplyLifecycleErr{acct: activeAcct, applyErr: applyErr}
	err := c.Handle(context.Background(), ev("apply-err-1", EventTenantSuspended, now.Add(-time.Minute)))
	if !errors.Is(err, applyErr) {
		t.Fatalf("expected apply error, got %v", err)
	}
}

type fakeAccountsApplyLifecycleErr struct {
	acct     *domain.BillingAccount
	applyErr error
}

func (f *fakeAccountsApplyLifecycleErr) AccountForUpdate(_ context.Context, _ string) (domain.BillingAccount, bool, error) {
	if f.acct != nil {
		return *f.acct, true, nil
	}
	return domain.BillingAccount{}, false, nil
}

func (f *fakeAccountsApplyLifecycleErr) ApplyLifecycle(_ context.Context, _ string, _ domain.LifecycleChange) error {
	return f.applyErr
}

// TestChange_OffboardedZeroAt covers line 145: when OffboardedAt is zero in a
// TenantOffboarded event, the event time is used instead.
func TestChange_OffboardedZeroAt(t *testing.T) {
	ev := TenantLifecycleEvent{
		EventID:      "off-1",
		Type:         EventTenantOffboarded,
		TenantID:     tenantA,
		Time:         now,
		OffboardedAt: time.Time{}, // zero → should use ev.Time
	}
	c := change(ev)
	if c.ClosedAt == nil || !c.ClosedAt.Equal(now) {
		t.Errorf("OffboardedAt zero: expected ClosedAt=%v, got %v", now, c.ClosedAt)
	}
	if c.To != domain.LifecycleOffboarded {
		t.Errorf("expected LifecycleOffboarded, got %v", c.To)
	}
}

// TestCheckLapse_LiveError covers line 162: when Subs.Live returns an error
// inside checkLapse, the error is propagated.
func TestCheckLapse_LiveError(t *testing.T) {
	liveErr := errors.New("subs live error in checkLapse")
	c := &LifecycleConsumer{Subs: &failLiveSubs{err: liveErr}}
	if err := c.checkLapse(context.Background(), ev("cl-err-1", EventTenantSuspended, now)); !errors.Is(err, liveErr) {
		t.Fatalf("expected live error, got %v", err)
	}
}

// TestUsageConsumer_OlderPeriodLogged covers line 208: when Upsert returns
// applied=false (the stored period is newer), a log line is emitted.
func TestUsageConsumer_OlderPeriodLogged(t *testing.T) {
	log := &capturingLog{}
	c := &UsageConsumer{
		Inbox: &fakeInbox{seen: map[string]bool{}},
		Usage: &notAppliedUsage{},
		Log:   log,
	}
	ev := UsagePeriodClosedEvent{
		EventID: "u1",
		Time:    now,
		Record:  domain.UsagePeriodRecord{TenantID: tenantA},
	}
	if err := c.Handle(context.Background(), ev); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(log.msgs) == 0 {
		t.Error("expected older-period log message, got none")
	}
}

// notAppliedUsage returns applied=false to simulate an older-period upsert.
type notAppliedUsage struct{ port.UsageRecordRepo }

func (n *notAppliedUsage) Upsert(_ context.Context, _ domain.UsagePeriodRecord) (bool, error) {
	return false, nil // not applied: stored period is newer
}

// TestCheckLapse_NilSubs covers the early-return branch of checkLapse when
// the consumer has no Subs repo (no subscription to check).
func TestCheckLapse_NilSubs(t *testing.T) {
	c := &LifecycleConsumer{} // Subs is nil
	if err := c.checkLapse(context.Background(), ev("e1", EventTenantSuspended, now)); err != nil {
		t.Fatalf("checkLapse with nil Subs: %v", err)
	}
}

// TestCheckLapse_LiveNonCancelledLogsWarning covers the branch that logs a
// SEV-3 warning when IAM suspends a tenant whose Billing subscription is
// still active (status != cancelled).
func TestCheckLapse_LiveNonCancelledLogsWarning(t *testing.T) {
	log := &capturingLog{}
	liveSub := &domain.Subscription{BillingSubscriptionID: "s1", TenantID: tenantA, Status: domain.StatusActive}
	c := &LifecycleConsumer{Subs: &fakeSubs{sub: liveSub}, Log: log}
	if err := c.checkLapse(context.Background(), ev("e1", EventTenantSuspended, now)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(log.msgs) == 0 {
		t.Error("expected SEV-3 warning logged for non-cancelled subscription")
	}
}
