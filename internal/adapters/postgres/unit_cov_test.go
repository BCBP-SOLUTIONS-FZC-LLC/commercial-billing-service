package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	pgdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgmigrate "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/migrate"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/jackc/pgx/v5/pgconn"
)

// recLog records every line by level.
type recLog struct {
	mu    sync.Mutex
	lines []string
	last  map[string]any
}

func (l *recLog) rec(level, msg string, f map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, level+" "+msg)
	l.last = f
}
func (l *recLog) Debug(m string, f map[string]any) { l.rec("debug", m, f) }
func (l *recLog) Info(m string, f map[string]any)  { l.rec("info", m, f) }
func (l *recLog) Warn(m string, f map[string]any)  { l.rec("warn", m, f) }
func (l *recLog) Error(m string, f map[string]any) { l.rec("error", m, f) }

// pgcommon's log lines reach Billing's logger with their fields as a map.
func TestLoggerAdapter(t *testing.T) {
	l := &recLog{}
	a := NewLoggerAdapter(l)
	a.Debug("d", pgdomain.Field{Key: "pool", Value: "app"})
	a.Info("i")
	a.Warn("w")
	a.Error("e", pgdomain.Field{Key: "sql", Value: "SELECT 1"}, pgdomain.Field{Key: "ms", Value: 3})
	if strings.Join(l.lines, ",") != "debug d,info i,warn w,error e" || l.last["sql"] != "SELECT 1" || l.last["ms"] != 3 {
		t.Errorf("lines %v last %v", l.lines, l.last)
	}
}

func TestExplainMigrationError(t *testing.T) {
	for in, want := range map[error]string{
		pgmigrate.ErrMigrationDirty:     "left the schema dirty",
		pgmigrate.ErrVersionNotInSource: "newer than this image",
		errBoom:                         "domain migrations: boom",
	} {
		err := explainMigrationError("domain migrations", in)
		if !errors.Is(err, in) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v → %v", in, err)
		}
	}
}

// An unreachable database fails the first (outbox) stage, with the stage named.
func TestMigrateSchemaUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := MigrateSchema(ctx, "postgres://u:p@127.0.0.1:1/db?sslmode=disable&connect_timeout=2", &recLog{})
	if err == nil || !strings.HasPrefix(err.Error(), "outbox schema:") {
		t.Fatalf("err = %v", err)
	}
}

func TestMigrationDSNPrefersMigrationURL(t *testing.T) {
	t.Setenv("MIGRATION_DATABASE_URL", "postgres://billing_migrator@db:5432/billing")
	got, err := MigrationDSN()
	if err != nil {
		t.Fatalf("MigrationDSN error: %v", err)
	}
	if got != "postgres://billing_migrator@db:5432/billing" {
		t.Errorf("MigrationDSN = %q", got)
	}
}

// A keyword DSN cannot carry another role's credentials: refused.
func TestRoleConfigNeedsURLDSN(t *testing.T) {
	t.Setenv("DATABASE_URL", "host=localhost user=billing_app dbname=billing")
	if _, err := AuditDrainerConfig(Role{User: "billing_audit_drainer", Password: "p"}, nil); err == nil || !strings.Contains(err.Error(), "not a URL") {
		t.Errorf("audit drainer: %v", err)
	}
	if _, err := OpenPools(context.Background(), PoolOptions{System: Role{User: "billing_system", Password: "p"}}); err == nil || !strings.Contains(err.Error(), "system pool") {
		t.Errorf("open pools: %v", err)
	}
}

func TestAuditDrainerConfigWithLogger(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://billing_app:x@db:5432/billing?sslmode=disable")
	cfg, err := AuditDrainerConfig(Role{User: "billing_audit_drainer", Password: "secret", MaxConns: 2}, &recLog{})
	if err != nil || cfg.Logger == nil || cfg.MinConns != 0 || cfg.MaxConns != 2 || !strings.Contains(cfg.DSN, "billing_audit_drainer:secret@") ||
		cfg.PoolName != AuditDrainerPoolName {
		t.Fatalf("cfg %+v %v", cfg, err)
	}
	if _, err := AuditDrainerConfig(Role{User: "billing_audit_drainer"}, nil); err == nil {
		t.Error("drainer without a password accepted")
	}
}

// A role pool smaller than pgcommon's minimum lowers the minimum with it.
func TestRoleConfigCapsMinConns(t *testing.T) {
	cfg, reuses, err := roleConfig(pgcommon.Config{DSN: "postgres://a:b@db/x", MinConns: 4, MaxConns: 10}, Role{User: "s", Password: "p", MaxConns: 2}, SystemPoolName)
	if err != nil || reuses || cfg.MaxConns != 2 || cfg.MinConns != 2 {
		t.Fatalf("cfg %+v reuses=%v %v", cfg, reuses, err)
	}
}

type spanRec struct{ names []string }

func (s *spanRec) StartSpan(ctx context.Context, name string) (context.Context, func()) {
	s.names = append(s.names, name)
	return ctx, func() {}
}

// An unreachable database fails OpenPools with the pool named.
func TestOpenPoolsUnreachable(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://billing_app:x@127.0.0.1:1/billing?sslmode=disable&connect_timeout=2")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := OpenPools(ctx, PoolOptions{Tracer: &spanRec{}, Log: &recLog{}})
	if err == nil {
		p.Close()
		t.Fatal("unreachable database accepted")
	}
	if !strings.HasPrefix(err.Error(), "app pool:") {
		t.Errorf("err = %v", err)
	}
}

// The prune-only outbox runner never publishes.
func TestRefusingPublisher(t *testing.T) {
	p := refusingPublisher{}
	if err := p.Publish(context.Background(), events.Envelope[json.RawMessage]{}); !errors.Is(err, errPruneOnly) {
		t.Errorf("Publish: %v", err)
	}
	if err := p.PublishBatch(context.Background(), nil); !errors.Is(err, errPruneOnly) {
		t.Errorf("PublishBatch: %v", err)
	}
}

// ── Event enqueuer ────────────────────────────────────────────────────────

type oddPayload struct {
	F        any `json:"f,omitempty"`
	invalid  bool
	noTenant bool
}

func (oddPayload) EventType() domain.EventType { return "TenantReactivated" }
func (p oddPayload) Tenant() string {
	if p.noTenant {
		return ""
	}
	return tid
}
func (p oddPayload) Validate() error {
	if p.invalid {
		return errors.New("invalid")
	}
	return nil
}

func okValidate(string, []byte) error { return nil }

func clock(at time.Time) pgcommon.Row { return fakeRow{vals: []any{at}} }

func TestEnqueueFailures(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	e := NewEventEnqueuer("commercial-billing", "1.0", okValidate)
	reactivated := domain.TenantReactivated{TenantID: tid, Source: domain.ReactivationSource, ReactivatedAt: now}

	if _, err := e.Enqueue(context.Background(), reactivated, port.EventMeta{}); !domain.HasCode(err, domain.ErrInternal) {
		t.Errorf("outside tx: %v", err)
	}
	if _, err := e.Enqueue(in(&fakeTx{}), oddPayload{invalid: true}, port.EventMeta{}); !domain.HasCode(err, domain.ErrInternal) {
		t.Errorf("invalid payload: %v", err)
	}
	if _, err := e.Enqueue(in(&fakeTx{}), oddPayload{F: func() {}}, port.EventMeta{}); err == nil || !strings.Contains(err.Error(), "marshal TenantReactivated") {
		t.Errorf("unencodable payload: %v", err)
	}
	strict := NewEventEnqueuer("commercial-billing", "1.0", func(string, []byte) error { return errors.New("schema says no") })
	if _, err := strict.Enqueue(in(&fakeTx{}), reactivated, port.EventMeta{}); !domain.HasCode(err, domain.ErrInternal) {
		t.Errorf("schema violation: %v", err)
	}
	if _, err := e.Enqueue(in(&fakeTx{}), reactivated, port.EventMeta{}); !errors.Is(err, errBoom) {
		t.Errorf("clock read: %v", err)
	}
	// The outbox refuses an event without an ordering key (the tenant).
	f := &fakeTx{row: []pgcommon.Row{clock(now)}}
	if _, err := e.Enqueue(in(f), oddPayload{noTenant: true}, port.EventMeta{UserAgent: "ua", CorrelationID: "c-1"}); err == nil || !strings.Contains(err.Error(), "ordering key") {
		t.Errorf("outbox insert: %v", err)
	}
}

// BIL-EVT-1: two events in one transaction at the same clock reading are
// 1 ms apart.
func TestNextEventTimeStrictlyIncreases(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 0, 0, 123456789, time.UTC)
	st := &txCtx{tx: &fakeTx{row: []pgcommon.Row{clock(now), clock(now)}}}
	a, err := nextEventTime(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	b, err := nextEventTime(context.Background(), st)
	if err != nil || !a.Equal(now.Truncate(time.Millisecond)) || b.Sub(a) != time.Millisecond {
		t.Fatalf("a %s b %s %v", a, b, err)
	}
}

// ── fakeExecTx ───────────────────────────────────────────────────────────────
// fakeExecTx extends fakeTx with an Exec that always returns errBoom, so
// we can cover the error path of Exec-based repository methods without a
// real database.

type fakeExecTx struct {
	*fakeTx
}

func (f *fakeExecTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errBoom
}

func inExec() context.Context {
	return withTx(context.Background(), &fakeExecTx{fakeTx: &fakeTx{}})
}

// ── Subscription repository ───────────────────────────────────────────────────

// Create: exec errors propagate.
func TestSubscriptionCreateExecError(t *testing.T) {
	wantBoom(t, "Create", NewSubscriptionRepository(nil).Create(inExec(), domain.Subscription{}, domain.SubscriptionItem{}))
}

// Live: QueryRow error (not no-rows) propagates.
func TestSubscriptionLiveRowError(t *testing.T) {
	_, _, err := NewSubscriptionRepository(nil).Live(in(&fakeTx{}), tid)
	wantBoom(t, "Live", err)
}

// Live: no-rows returns (zero, false, nil).
func TestSubscriptionLiveNotFound(t *testing.T) {
	_, found, err := NewSubscriptionRepository(nil).Live(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("Live not-found: found=%v err=%v", found, err)
	}
}

// Latest: QueryRow error propagates; Latest no-rows → (zero, false, nil).
func TestSubscriptionLatest(t *testing.T) {
	_, _, err := NewSubscriptionRepository(nil).Latest(in(&fakeTx{}), tid)
	wantBoom(t, "Latest error", err)

	_, found, err := NewSubscriptionRepository(nil).Latest(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("Latest not-found: found=%v err=%v", found, err)
	}
}

// SetItem: exec error propagates.
func TestSubscriptionSetItemExecError(t *testing.T) {
	wantBoom(t, "SetItem", NewSubscriptionRepository(nil).SetItem(inExec(), domain.SubscriptionItem{}))
}

// AppendHistory: exec error propagates.
func TestSubscriptionAppendHistoryExecError(t *testing.T) {
	wantBoom(t, "AppendHistory", NewSubscriptionRepository(nil).AppendHistory(inExec(), domain.StatusHistoryEntry{}))
}

// ── Account repository ────────────────────────────────────────────────────────

// Create: exec error propagates.
func TestAccountCreateExecError(t *testing.T) {
	wantBoom(t, "Account.Create", NewAccountRepository(nil).Create(inExec(), domain.BillingAccount{}))
}

// Get: QueryRow error propagates; no-rows → SUBSCRIPTION_NOT_FOUND.
func TestAccountGetErrors(t *testing.T) {
	_, err := NewAccountRepository(nil).Get(in(&fakeTx{}), tid)
	wantBoom(t, "Account.Get query", err)

	_, err = NewAccountRepository(nil).Get(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	wantCode(t, "Account.Get not-found", err, domain.ErrSubscriptionNotFound)
}

// MinimiseContact: exec error propagates.
func TestAccountMinimiseContactExecError(t *testing.T) {
	wantBoom(t, "MinimiseContact", NewAccountRepository(nil).MinimiseContact(inExec(), tid, time.Now()))
}

// ReturnToTrial: exec error propagates.
func TestAccountReturnToTrialExecError(t *testing.T) {
	wantBoom(t, "ReturnToTrial", NewAccountRepository(nil).ReturnToTrial(inExec(), tid, time.Now()))
}

// SetDefaultPM: exec error propagates.
func TestAccountSetDefaultPMExecError(t *testing.T) {
	wantBoom(t, "SetDefaultPM", NewAccountRepository(nil).SetDefaultPM(inExec(), tid, true))
}

// ── Addon repository ──────────────────────────────────────────────────────────

// Insert: exec error propagates.
func TestAddonInsertExecError(t *testing.T) {
	wantBoom(t, "Addon.Insert", NewAddonRepository(nil).Insert(inExec(), domain.QuotaAddonPurchase{}))
}

// one (Get/ByIdempotencyKey/ByProviderInvoice): QueryRow error propagates; no-rows → (zero,false,nil).
func TestAddonOneErrors(t *testing.T) {
	_, _, err := NewAddonRepository(nil).Get(in(&fakeTx{}), tid)
	wantBoom(t, "Addon.Get", err)

	_, found, err := NewAddonRepository(nil).Get(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("Addon.Get not-found: found=%v err=%v", found, err)
	}

	_, _, err = NewAddonRepository(nil).ByIdempotencyKey(in(&fakeTx{}), tid, "key")
	wantBoom(t, "Addon.ByIdempotencyKey", err)

	_, _, err = NewAddonRepository(nil).ByProviderInvoice(in(&fakeTx{}), tid, "in_1")
	wantBoom(t, "Addon.ByProviderInvoice", err)
}

// Update: exec error propagates.
func TestAddonUpdateExecError(t *testing.T) {
	wantBoom(t, "Addon.Update", NewAddonRepository(nil).Update(inExec(), domain.QuotaAddonPurchase{}))
}

// ConfirmedTokensSince: QueryRow error propagates.
func TestAddonConfirmedTokensSinceError(t *testing.T) {
	_, err := NewAddonRepository(nil).ConfirmedTokensSince(in(&fakeTx{}), tid, "pack", time.Now())
	wantBoom(t, "ConfirmedTokensSince", err)
}

// TrialUsage: QueryRow error propagates.
func TestAddonTrialUsageError(t *testing.T) {
	_, err := NewAddonRepository(nil).TrialUsage(in(&fakeTx{}), tid)
	wantBoom(t, "TrialUsage", err)
}

// TrialCap: QueryRow error propagates; no-rows → (zero, false, nil).
func TestAddonTrialCapErrors(t *testing.T) {
	_, _, err := NewAddonRepository(nil).TrialCap(in(&fakeTx{}), tid)
	wantBoom(t, "TrialCap error", err)

	_, found, err := NewAddonRepository(nil).TrialCap(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("TrialCap not-found: found=%v err=%v", found, err)
	}
}

// UpsertTrialCap: QueryRow error propagates; no-rows → ErrTrialCapChanged.
func TestAddonUpsertTrialCapErrors(t *testing.T) {
	_, err := NewAddonRepository(nil).UpsertTrialCap(in(&fakeTx{}), domain.TrialAddonCap{TenantID: tid}, 0)
	wantBoom(t, "UpsertTrialCap insert error", err)

	_, err = NewAddonRepository(nil).UpsertTrialCap(in(&fakeTx{row: []pgcommon.Row{noRows}}), domain.TrialAddonCap{TenantID: tid}, 0)
	if !errors.Is(err, port.ErrTrialCapChanged) {
		t.Errorf("UpsertTrialCap DO NOTHING: %v", err)
	}

	_, err = NewAddonRepository(nil).UpsertTrialCap(in(&fakeTx{}), domain.TrialAddonCap{TenantID: tid}, 1)
	wantBoom(t, "UpsertTrialCap update error", err)

	_, err = NewAddonRepository(nil).UpsertTrialCap(in(&fakeTx{row: []pgcommon.Row{noRows}}), domain.TrialAddonCap{TenantID: tid}, 1)
	if !errors.Is(err, port.ErrTrialCapChanged) {
		t.Errorf("UpsertTrialCap version conflict: %v", err)
	}
}

// DeleteTrialCap: exec error propagates.
func TestAddonDeleteTrialCapExecError(t *testing.T) {
	wantBoom(t, "DeleteTrialCap", NewAddonRepository(nil).DeleteTrialCap(inExec(), tid))
}

// AppendTrialCapChange: exec error propagates.
func TestAddonAppendTrialCapChangeExecError(t *testing.T) {
	wantBoom(t, "AppendTrialCapChange", NewAddonRepository(nil).AppendTrialCapChange(inExec(), domain.TrialCapChange{}))
}

// List scan errors propagate.
func TestAddonListScanError(t *testing.T) {
	_, err := NewAddonRepository(nil).List(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), tid, "", 10)
	wantBoom(t, "Addon.List scan", err)
}

// ActivePacks scan errors propagate.
func TestAddonActivePacksScanError(t *testing.T) {
	_, err := NewAddonRepository(nil).ActivePacks(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), "USD", "stripe", time.Now())
	wantBoom(t, "ActivePacks scan", err)
}

// ── Seat repositories ─────────────────────────────────────────────────────────

// SeatPurchase.Insert: exec error propagates.
func TestSeatPurchaseInsertExecError(t *testing.T) {
	wantBoom(t, "SeatPurchase.Insert", NewSeatPurchaseRepository(nil).Insert(inExec(), domain.SeatPurchase{}))
}

// SeatPurchase.one: QueryRow error propagates; no-rows → (zero,false,nil).
func TestSeatPurchaseOneErrors(t *testing.T) {
	_, _, err := NewSeatPurchaseRepository(nil).Get(in(&fakeTx{}), tid)
	wantBoom(t, "SeatPurchase.Get error", err)

	_, found, err := NewSeatPurchaseRepository(nil).Get(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("SeatPurchase.Get not-found: found=%v err=%v", found, err)
	}

	_, _, err = NewSeatPurchaseRepository(nil).Open(in(&fakeTx{}), tid)
	wantBoom(t, "SeatPurchase.Open error", err)

	_, _, err = NewSeatPurchaseRepository(nil).ByProviderInvoice(in(&fakeTx{}), tid, "in_1")
	wantBoom(t, "SeatPurchase.ByProviderInvoice error", err)
}

// SeatPurchase.Update: exec error propagates.
func TestSeatPurchaseUpdateExecError(t *testing.T) {
	wantBoom(t, "SeatPurchase.Update", NewSeatPurchaseRepository(nil).Update(inExec(), domain.SeatPurchase{}))
}

// SeatPurchase.List scan errors propagate.
func TestSeatPurchaseListScanError(t *testing.T) {
	_, err := NewSeatPurchaseRepository(nil).List(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), tid, "", 10)
	wantBoom(t, "SeatPurchase.List scan", err)
}

// Schedule.Insert: exec error propagates.
func TestScheduleInsertExecError(t *testing.T) {
	wantBoom(t, "Schedule.Insert", NewScheduleRepository(nil, nil).Insert(inExec(), domain.SeatChangeSchedule{}))
}

// Schedule.one: QueryRow error propagates; no-rows → (zero,false,nil).
func TestScheduleOneErrors(t *testing.T) {
	_, _, err := NewScheduleRepository(nil, nil).Get(in(&fakeTx{}), tid)
	wantBoom(t, "Schedule.Get error", err)

	_, found, err := NewScheduleRepository(nil, nil).Get(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("Schedule.Get not-found: found=%v err=%v", found, err)
	}

	_, _, err = NewScheduleRepository(nil, nil).Open(in(&fakeTx{}), tid)
	wantBoom(t, "Schedule.Open error", err)

	_, _, err = NewScheduleRepository(nil, nil).Latest(in(&fakeTx{}), tid)
	wantBoom(t, "Schedule.Latest error", err)
}

// Schedule.Update: exec error propagates.
func TestScheduleUpdateExecError(t *testing.T) {
	wantBoom(t, "Schedule.Update", NewScheduleRepository(nil, nil).Update(inExec(), domain.SeatChangeSchedule{}))
}

// Schedule.Due scan errors propagate.
func TestScheduleDueScanError(t *testing.T) {
	_, err := NewScheduleRepository(nil, nil).Due(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), time.Now(), 10)
	wantBoom(t, "Schedule.Due scan", err)
}

// ── Plan change repository ────────────────────────────────────────────────────

// PlanChange.Insert: exec error propagates.
func TestPlanChangeInsertExecError(t *testing.T) {
	wantBoom(t, "PlanChange.Insert", NewPlanChangeRepository(nil, nil).Insert(inExec(), domain.PlanChangeRequest{}))
}

// PlanChange.one: QueryRow error propagates; no-rows → (zero,false,nil).
func TestPlanChangeOneErrors(t *testing.T) {
	_, _, err := NewPlanChangeRepository(nil, nil).Get(in(&fakeTx{}), tid, tid)
	wantBoom(t, "PlanChange.Get error", err)

	_, found, err := NewPlanChangeRepository(nil, nil).Get(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid, tid)
	if found || err != nil {
		t.Errorf("PlanChange.Get not-found: found=%v err=%v", found, err)
	}

	_, _, err = NewPlanChangeRepository(nil, nil).Open(in(&fakeTx{}), tid)
	wantBoom(t, "PlanChange.Open error", err)

	_, _, err = NewPlanChangeRepository(nil, nil).ByProviderInvoice(in(&fakeTx{}), tid, "in_1")
	wantBoom(t, "PlanChange.ByProviderInvoice error", err)
}

// PlanChange.Update: exec error propagates.
func TestPlanChangeUpdateExecError(t *testing.T) {
	wantBoom(t, "PlanChange.Update", NewPlanChangeRepository(nil, nil).Update(inExec(), domain.PlanChangeRequest{}))
}

// DueDowngrades scan error propagates.
func TestPlanChangeDueDowngradesScanError(t *testing.T) {
	_, err := NewPlanChangeRepository(nil, nil).DueDowngrades(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), time.Now(), 10)
	wantBoom(t, "DueDowngrades scan", err)
}

// Preview.Save: exec error propagates.
func TestPreviewSaveExecError(t *testing.T) {
	wantBoom(t, "Preview.Save", NewPreviewRepository(nil).Save(inExec(), tid, "prev-1", []byte(`{}`), time.Now()))
}

// Preview.Load: QueryRow error propagates; no-rows → (nil, zero, false, nil).
func TestPreviewLoadErrors(t *testing.T) {
	_, _, _, err := NewPreviewRepository(nil).Load(in(&fakeTx{}), tid, "prev-1")
	wantBoom(t, "Preview.Load error", err)

	body, _, found, err := NewPreviewRepository(nil).Load(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid, "prev-1")
	if body != nil || found || err != nil {
		t.Errorf("Preview.Load not-found: body=%v found=%v err=%v", body, found, err)
	}
}

// ── Money repository ──────────────────────────────────────────────────────────

// InsertAdjustment: exec error propagates.
func TestMoneyInsertAdjustmentExecError(t *testing.T) {
	wantBoom(t, "InsertAdjustment", NewMoneyRepository(nil).InsertAdjustment(inExec(), domain.Adjustment{}))
}

// AdjustmentByKey: QueryRow error propagates; no-rows → (zero, false, nil).
func TestMoneyAdjustmentByKeyErrors(t *testing.T) {
	_, _, err := NewMoneyRepository(nil).AdjustmentByKey(in(&fakeTx{}), tid, "key")
	wantBoom(t, "AdjustmentByKey error", err)

	_, found, err := NewMoneyRepository(nil).AdjustmentByKey(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid, "key")
	if found || err != nil {
		t.Errorf("AdjustmentByKey not-found: found=%v err=%v", found, err)
	}
}

// SetAdjustmentRef: exec error propagates.
func TestMoneySetAdjustmentRefExecError(t *testing.T) {
	wantBoom(t, "SetAdjustmentRef", NewMoneyRepository(nil).SetAdjustmentRef(inExec(), tid, "ref"))
}

// InsertRefund: exec error propagates.
func TestMoneyInsertRefundExecError(t *testing.T) {
	wantBoom(t, "InsertRefund", NewMoneyRepository(nil).InsertRefund(inExec(), domain.Refund{}))
}

// RefundByKey: QueryRow error propagates; no-rows → (zero, false, nil).
func TestMoneyRefundByKeyErrors(t *testing.T) {
	_, _, err := NewMoneyRepository(nil).RefundByKey(in(&fakeTx{}), tid, "key")
	wantBoom(t, "RefundByKey error", err)

	_, found, err := NewMoneyRepository(nil).RefundByKey(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid, "key")
	if found || err != nil {
		t.Errorf("RefundByKey not-found: found=%v err=%v", found, err)
	}
}

// RefundByProvider: QueryRow error propagates; no-rows → (zero, false, nil).
func TestMoneyRefundByProviderErrors(t *testing.T) {
	_, _, err := NewMoneyRepository(nil).RefundByProvider(in(&fakeTx{}), "re_1")
	wantBoom(t, "RefundByProvider error", err)

	_, found, err := NewMoneyRepository(nil).RefundByProvider(in(&fakeTx{row: []pgcommon.Row{noRows}}), "re_1")
	if found || err != nil {
		t.Errorf("RefundByProvider not-found: found=%v err=%v", found, err)
	}
}

// UpdateRefund: exec error propagates.
func TestMoneyUpdateRefundExecError(t *testing.T) {
	wantBoom(t, "UpdateRefund", NewMoneyRepository(nil).UpdateRefund(inExec(), domain.Refund{}))
}

// UpsertDispute: QueryRow error propagates.
func TestMoneyUpsertDisputeError(t *testing.T) {
	_, err := NewMoneyRepository(nil).UpsertDispute(in(&fakeTx{}), domain.Dispute{})
	wantBoom(t, "UpsertDispute error", err)
}

// DecideDispute: exec error propagates.
func TestMoneyDecideDisputeExecError(t *testing.T) {
	wantBoom(t, "DecideDispute", NewMoneyRepository(nil).DecideDispute(inExec(), tid, "accept", tid))
}

// Disputes scan errors propagate.
func TestMoneyDisputesScanError(t *testing.T) {
	_, err := NewMoneyRepository(nil).Disputes(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), tid)
	wantBoom(t, "Disputes scan", err)
}

// RefundsForInvoice scan errors propagate.
func TestMoneyRefundsForInvoiceScanError(t *testing.T) {
	_, err := NewMoneyRepository(nil).RefundsForInvoice(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), tid)
	wantBoom(t, "RefundsForInvoice scan", err)
}

// ── Invoice repository ────────────────────────────────────────────────────────

// Link: exec error propagates.
func TestInvoiceLinkExecError(t *testing.T) {
	wantBoom(t, "Invoice.Link", NewInvoiceRepository(nil).Link(inExec(), tid, tid, "subscription", tid))
}

// SetHeld: exec error propagates.
func TestInvoiceSetHeldExecError(t *testing.T) {
	wantBoom(t, "Invoice.SetHeld", NewInvoiceRepository(nil).SetHeld(inExec(), tid))
}

// Dispose: exec error propagates.
func TestInvoiceDisposeExecError(t *testing.T) {
	wantBoom(t, "Invoice.Dispose", NewInvoiceRepository(nil).Dispose(inExec(), tid, "void", "test", tid, time.Now(), "void"))
}

// AddRefunded: exec error propagates.
func TestInvoiceAddRefundedExecError(t *testing.T) {
	wantBoom(t, "Invoice.AddRefunded", NewInvoiceRepository(nil).AddRefunded(inExec(), tid, 100))
}

// List scan errors propagate.
func TestInvoiceListScanError(t *testing.T) {
	_, err := NewInvoiceRepository(nil).List(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), tid, "", "", "", false, 10)
	wantBoom(t, "Invoice.List scan", err)
}

// ── Conversion repositories ───────────────────────────────────────────────────

// Checkout.Insert: exec error propagates.
func TestCheckoutInsertExecError(t *testing.T) {
	wantBoom(t, "Checkout.Insert", NewCheckoutRepository(nil).Insert(inExec(), domain.CheckoutSession{}))
}

// Checkout.one: QueryRow error propagates; no-rows → (zero, false, nil).
func TestCheckoutOneErrors(t *testing.T) {
	_, _, err := NewCheckoutRepository(nil).Open(in(&fakeTx{}), tid, "subscription")
	wantBoom(t, "Checkout.Open error", err)

	_, found, err := NewCheckoutRepository(nil).Open(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid, "subscription")
	if found || err != nil {
		t.Errorf("Checkout.Open not-found: found=%v err=%v", found, err)
	}

	_, _, err = NewCheckoutRepository(nil).ByProviderSession(in(&fakeTx{}), "sess_1")
	wantBoom(t, "Checkout.ByProviderSession error", err)

	_, _, err = NewCheckoutRepository(nil).GetSession(in(&fakeTx{}), tid)
	wantBoom(t, "Checkout.GetSession error", err)
}

// Checkout.SetProviderSession: exec error propagates.
func TestCheckoutSetProviderSessionExecError(t *testing.T) {
	wantBoom(t, "Checkout.SetProviderSession", NewCheckoutRepository(nil).SetProviderSession(inExec(), tid, "sess", time.Now()))
}

// Checkout.SetStatus: exec error propagates.
func TestCheckoutSetStatusExecError(t *testing.T) {
	wantBoom(t, "Checkout.SetStatus", NewCheckoutRepository(nil).SetStatus(inExec(), tid, "expired"))
}

// Checkout.ExpireAll: exec error propagates.
func TestCheckoutExpireAllExecError(t *testing.T) {
	wantBoom(t, "Checkout.ExpireAll", NewCheckoutRepository(nil).ExpireAll(inExec(), tid))
}

// Checkout.MarkDefaultApplied: exec error propagates.
func TestCheckoutMarkDefaultAppliedExecError(t *testing.T) {
	wantBoom(t, "Checkout.MarkDefaultApplied", NewCheckoutRepository(nil).MarkDefaultApplied(inExec(), tid))
}

// Saga.Insert: exec error propagates.
func TestSagaInsertExecError(t *testing.T) {
	wantBoom(t, "Saga.Insert", NewSagaRepository(nil, nil).Insert(inExec(), domain.ConversionSaga{}))
}

// Saga.one: QueryRow error propagates; no-rows → (zero, false, nil).
func TestSagaOneErrors(t *testing.T) {
	_, _, err := NewSagaRepository(nil, nil).Get(in(&fakeTx{}), tid)
	wantBoom(t, "Saga.Get error", err)

	_, found, err := NewSagaRepository(nil, nil).Get(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("Saga.Get not-found: found=%v err=%v", found, err)
	}

	_, _, err = NewSagaRepository(nil, nil).BySubscription(in(&fakeTx{}), tid)
	wantBoom(t, "Saga.BySubscription error", err)
}

// Saga.Update valid state: exec error propagates.
func TestSagaUpdateValidStateExecError(t *testing.T) {
	s := domain.ConversionSaga{State: domain.SagaPaymentConfirmed}
	wantBoom(t, "Saga.Update exec", NewSagaRepository(nil, nil).Update(inExec(), s))
}

// Saga.Due scan error propagates.
func TestSagaDueScanError(t *testing.T) {
	_, err := NewSagaRepository(nil, nil).Due(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), time.Now(), 10)
	wantBoom(t, "Saga.Due scan", err)
}

// ── Consumer repositories ─────────────────────────────────────────────────────

// LockTenant: exec error propagates.
func TestLockTenantExecError(t *testing.T) {
	wantBoom(t, "LockTenant exec", TenantLocker{}.LockTenant(withTx(context.Background(), &fakeExecTx{fakeTx: &fakeTx{}}), tid))
}

// ApplyLifecycle: QueryRow no-rows → not-found; exec error propagates.
func TestLifecycleApplyErrors(t *testing.T) {
	wantBoom(t, "ApplyLifecycle exec", NewLifecycleRepository(nil).ApplyLifecycle(inExec(), tid, domain.LifecycleChange{}))
}

// AccountForUpdate: QueryRow error propagates; no-rows → (zero, false, nil).
func TestLifecycleAccountForUpdateErrors(t *testing.T) {
	_, _, err := NewLifecycleRepository(nil).AccountForUpdate(in(&fakeTx{}), tid)
	wantBoom(t, "AccountForUpdate error", err)

	_, found, err := NewLifecycleRepository(nil).AccountForUpdate(in(&fakeTx{row: []pgcommon.Row{noRows}}), tid)
	if found || err != nil {
		t.Errorf("AccountForUpdate not-found: found=%v err=%v", found, err)
	}
}

// UsageRecord.Upsert: exec error propagates.
func TestUsageRecordUpsertExecError(t *testing.T) {
	_, err := NewUsageRecordRepository(nil).Upsert(inExec(), domain.UsagePeriodRecord{})
	wantBoom(t, "UsageRecord.Upsert", err)
}

// EmissionRepository.Schedule: exec error propagates.
func TestEmissionScheduleExecError(t *testing.T) {
	_, err := NewEmissionRepository(nil, nil).Schedule(inExec(), domain.ScheduledEmission{})
	wantBoom(t, "Emission.Schedule exec", err)
}

// EmissionRepository.ClaimDue scan error propagates.
func TestEmissionClaimDueScanError(t *testing.T) {
	_, err := NewEmissionRepository(nil, nil).ClaimDue(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), tid, time.Now())
	wantBoom(t, "Emission.ClaimDue scan", err)
}

// EmissionRepository.Finish: exec error propagates.
func TestEmissionFinishExecError(t *testing.T) {
	wantBoom(t, "Emission.Finish", NewEmissionRepository(nil, nil).Finish(inExec(), tid, nil))
}

// ── Job repository ────────────────────────────────────────────────────────────

// MarkSagaAlerted: exec error propagates.
func TestJobMarkSagaAlertedExecError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).MarkSagaAlerted(inExec(), tid)
	wantBoom(t, "MarkSagaAlerted exec", err)
}

// StaleWork scan error propagates.
func TestJobStaleWorkScanError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).StaleWork(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), time.Now(), time.Now(), time.Now(), 10)
	wantBoom(t, "StaleWork scan", err)
}

// LiveSubscriptions scan error propagates.
func TestJobLiveSubscriptionsScanError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).LiveSubscriptions(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), "", 10)
	wantBoom(t, "LiveSubscriptions scan", err)
}

// PIICandidates scan error propagates.
func TestJobPIICandidatesScanError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).PIICandidates(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), time.Now(), time.Now(), 10)
	wantBoom(t, "PIICandidates scan", err)
}

// ExpiredIdempotencyTenants scan error propagates.
func TestJobExpiredIdempotencyTenantsScanError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).ExpiredIdempotencyTenants(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), time.Now(), 10)
	wantBoom(t, "ExpiredIdempotencyTenants scan", err)
}

// PruneIdempotency: exec error propagates.
func TestJobPruneIdempotencyExecError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).PruneIdempotency(inExec(), time.Now())
	wantBoom(t, "PruneIdempotency exec", err)
}

// RecentResyncs: QueryRow error propagates.
func TestJobRecentResyncsError(t *testing.T) {
	_, err := NewJobRepository(nil, nil).RecentResyncs(in(&fakeTx{}), tid, time.Now())
	wantBoom(t, "RecentResyncs error", err)
}

// ── Recon repository ──────────────────────────────────────────────────────────

// Queue: exec error propagates.
func TestReconQueueExecError(t *testing.T) {
	wantBoom(t, "Recon.Queue exec", NewReconRepository(nil).Queue(inExec(), port.ReconRun{}))
}

// Claim: QueryRow error propagates; no-rows → (zero, false, nil).
func TestReconClaimErrors(t *testing.T) {
	_, _, err := NewReconRepository(nil).Claim(in(&fakeTx{}), "worker")
	wantBoom(t, "Recon.Claim error", err)

	_, found, err := NewReconRepository(nil).Claim(in(&fakeTx{row: []pgcommon.Row{noRows}}), "worker")
	if found || err != nil {
		t.Errorf("Recon.Claim not-found: found=%v err=%v", found, err)
	}
}

// AddFinding: exec error propagates.
func TestReconAddFindingExecError(t *testing.T) {
	wantBoom(t, "Recon.AddFinding", NewReconRepository(nil).AddFinding(inExec(), tid, port.ReconFinding{}))
}

// Finish: exec error propagates.
func TestReconFinishExecError(t *testing.T) {
	wantBoom(t, "Recon.Finish", NewReconRepository(nil).Finish(inExec(), tid, "done", nil, nil))
}

// InvoiceMirrors: query error propagates.
func TestReconInvoiceMirrorsQueryError(t *testing.T) {
	_, err := NewReconRepository(nil).InvoiceMirrors(in(&fakeTx{}), "stripe", []string{"in_1"})
	wantBoom(t, "Recon.InvoiceMirrors query", err)
}

// InvoiceMirrors: scan error propagates.
func TestReconInvoiceMirrorsScanError(t *testing.T) {
	_, err := NewReconRepository(nil).InvoiceMirrors(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), "stripe", nil)
	wantBoom(t, "Recon.InvoiceMirrors scan", err)
}

// UnknownCustomerEvents scan error propagates.
func TestReconUnknownCustomerEventsScanError(t *testing.T) {
	_, err := NewReconRepository(nil).UnknownCustomerEvents(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), "stripe", time.Now(), time.Now())
	wantBoom(t, "UnknownCustomerEvents scan", err)
}

// BillingSubscriptions scan error propagates.
func TestReconBillingSubscriptionsScanError(t *testing.T) {
	_, err := NewReconRepository(nil).BillingSubscriptions(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), "stripe")
	wantBoom(t, "BillingSubscriptions scan", err)
}

// ── System repositories ───────────────────────────────────────────────────────

// PriceAt: QueryRow error propagates; no-rows → (zero, false, nil).
func TestPriceAtErrors(t *testing.T) {
	_, _, err := NewPriceRepository(nil).PriceAt(in(&fakeTx{}), "starter", "monthly", "USD", "stripe", time.Now())
	wantBoom(t, "PriceAt error", err)

	_, found, err := NewPriceRepository(nil).PriceAt(in(&fakeTx{row: []pgcommon.Row{noRows}}), "starter", "monthly", "USD", "stripe", time.Now())
	if found || err != nil {
		t.Errorf("PriceAt not-found: found=%v err=%v", found, err)
	}
}

// CertificationRepository.Enabling: QueryRow error propagates; no-rows → (zero, false, nil).
func TestCertificationEnablingErrors(t *testing.T) {
	_, _, err := NewCertificationRepository(nil).Enabling(in(&fakeTx{}), "stripe", "1.1.0", "cert-1.1")
	wantBoom(t, "Enabling error", err)

	_, found, err := NewCertificationRepository(nil).Enabling(in(&fakeTx{row: []pgcommon.Row{noRows}}), "stripe", "1.1.0", "cert-1.1")
	if found || err != nil {
		t.Errorf("Enabling not-found: found=%v err=%v", found, err)
	}
}

// SystemRepository.TenantForCustomer: QueryRow error propagates; no-rows → ("", false, nil).
func TestSystemTenantForCustomerErrors(t *testing.T) {
	_, _, err := NewSystemRepository(nil).TenantForCustomer(in(&fakeTx{}), "stripe", "cus_1")
	wantBoom(t, "TenantForCustomer error", err)

	id, found, err := NewSystemRepository(nil).TenantForCustomer(in(&fakeTx{row: []pgcommon.Row{noRows}}), "stripe", "cus_1")
	if id != "" || found || err != nil {
		t.Errorf("TenantForCustomer not-found: id=%q found=%v err=%v", id, found, err)
	}
}

// FollowUp.Due scan error propagates.
func TestFollowUpDueScanError(t *testing.T) {
	_, err := NewFollowUpRepository(nil).Due(in(&fakeTx{query: []func() (pgcommon.Rows, error){badRows()}}), true, 10)
	wantBoom(t, "FollowUp.Due scan", err)
}
