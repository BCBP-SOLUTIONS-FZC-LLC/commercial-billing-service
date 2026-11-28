//go:build integration

package flows_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// BL-OQ-32 (rev 0.77, §8.7, §13.2): the trial-addon-report CronJob stores
// the previous month's trial add-on report once, as billing_system across
// tenants, with one commercial.cross_tenant_job.ran entry; B-O19 serves it.
// The month is far in the future so no other test's rows fall in it.
func TestTrialAddonReportJob(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	mar := func(day int) time.Time { return time.Date(2031, 3, day, 12, 0, 0, 0, time.UTC) }
	a, b := newTenant(), newTenant()
	aPaid, aExpired, bPaid, bPaid2, bNotTrial, aFeb := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	inv, ref, disp := uuid.NewString(), uuid.NewString(), uuid.NewString()
	op := "00000000-0000-0000-0000-0000000000c1"
	mustNoErr(t, sql(ctx, `INSERT INTO billing_accounts (tenant_id, provider, provider_customer_id, currency, iam_lifecycle)
		VALUES ($1::uuid, 'stripe', 'cus_rep_'||$1::text, 'USD', 'trial'), ($2::uuid, 'stripe', 'cus_rep_'||$2::text, 'USD', 'active')`, a, b))
	mustNoErr(t, sql(ctx, `INSERT INTO subscriptions (billing_subscription_id, tenant_id, provider, origin, plan, interval, status, current_period_end, converted_at)
		VALUES ($1, $2, 'stripe', 'trial_conversion', 'pro', 'month', 'active', $3, $4)`, uuid.NewString(), b, mar(28).AddDate(0, 1, 0), mar(28)))
	add := func(id, tenant, status string, packs int, trial bool, created time.Time, confirmed *time.Time) {
		mustNoErr(t, sql(ctx, `INSERT INTO quota_addon_purchases (purchase_id, tenant_id, pack_code, pack_quantity, tokens_total, amount_minor, currency,
			status, requested_by, idempotency_key, confirmed_at, created_at, trial_purchase)
			VALUES ($1::uuid, $2, 'tok_500k', $3::int, $3::int * 500000, $3::int * 4900, 'USD', $4, $5, 'k-'||$1::text, $6, $7, $8)`,
			id, tenant, packs, status, op, confirmed, created, trial))
	}
	at := func(t time.Time) *time.Time { return &t }
	add(aPaid, a, "confirmed", 1, true, mar(2), at(mar(2)))
	add(aExpired, a, "expired", 1, true, mar(5), nil)
	add(aFeb, a, "confirmed", 1, true, mar(1).AddDate(0, -1, 0), at(mar(1).AddDate(0, -1, 0))) // February: not in March
	add(bPaid, b, "confirmed", 1, true, mar(10), at(mar(10)))
	add(bPaid2, b, "confirmed", 1, true, mar(12), at(mar(12)))
	add(bNotTrial, b, "confirmed", 2, false, mar(29), at(mar(29))) // after conversion: not a trial purchase
	// A's March pack: invoiced, refunded and disputed (lost).
	mustNoErr(t, sql(ctx, `INSERT INTO invoices (invoice_id, tenant_id, provider, provider_invoice_id, kind, status, currency, amount_due_minor, amount_paid_minor, provider_updated_at)
		VALUES ($1::uuid, $2, 'stripe', 'in_rep_'||$1::text, 'token_addon', 'paid', 'USD', 4900, 4900, $3)`, inv, a, mar(2)))
	mustNoErr(t, sql(ctx, `INSERT INTO invoice_links (invoice_id, tenant_id, ref_type, ref_id) VALUES ($1, $2, 'quota_addon_purchase', $3)`, inv, a, aPaid))
	mustNoErr(t, sql(ctx, `INSERT INTO refunds (refund_id, tenant_id, invoice_id, amount_minor, currency, category, reason, status, addon_purchase_id, addon_tokens,
		actor_id, idempotency_key, created_at) VALUES ($1::uuid, $2, $3, 4900, 'USD', 'billing_error', 'charged twice by mistake', 'succeeded', $4, 500000, $5, 'r-'||$1::text, $6)`,
		ref, a, inv, aPaid, op, mar(3)))
	mustNoErr(t, sql(ctx, `INSERT INTO disputes (dispute_id, tenant_id, provider, provider_dispute_id, kind, payment_ref, invoice_id, is_conversion_payment,
		within_revert_window, provider_status, opened_at, updated_at) VALUES ($1::uuid, $2, 'stripe', 'dp_'||$1::text, 'dispute', 'ch_1', $3, false, false, 'lost', $4, $5)`,
		disp, a, inv, mar(4), mar(20)))

	// Cap history (rev 0.78): A raised then lowered by an operator (45000
	// added); B's override removed by its conversion; a February change is
	// outside the month.
	hist := func(tenant, source string, oldP, newP int, oldA, newA int64, at time.Time) {
		mustNoErr(t, sql(ctx, `INSERT INTO trial_addon_cap_history (change_id, tenant_id, source, old_max_packs, new_max_packs, old_max_amount_minor,
			new_max_amount_minor, reason, changed_by, changed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, 'Enterprise PoC approved', $8, $9)`,
			uuid.NewString(), tenant, source, oldP, newP, oldA, newA, op, at))
	}
	hist(a, "operator", 1, 5, 5000, 50000, mar(6))
	hist(a, "operator", 5, 3, 50000, 20000, mar(8))
	hist(a, "operator", 1, 2, 5000, 9800, mar(1).AddDate(0, -1, 0))
	hist(b, "conversion", 2, 1, 9800, 5000, mar(28))

	e.now = time.Date(2031, 4, 1, 6, 0, 0, 0, time.UTC)
	if res, err := e.svc.RunTrialAddonReport(ctx); err != nil || res.Handled != 1 {
		t.Fatalf("first run %+v %v", res, err)
	}
	e.now = e.now.Add(24 * time.Hour)
	if res, err := e.svc.RunTrialAddonReport(ctx); err != nil || res.Handled != 0 { // stored: later runs of the month do nothing
		t.Fatalf("second run %+v %v", res, err)
	}
	if n := scalar[int](t, `SELECT count(*) FROM pending_audit_entries WHERE tenant_id = '00000000-0000-0000-0000-0000000000b1'
		AND entry->>'entry_type' = 'commercial.cross_tenant_job.ran' AND entry::text LIKE '%trial_addon_report%2031-03%'`); n != 1 {
		t.Fatalf("audit entries %d", n)
	}

	f, err := e.svc.GetTrialAddonReport(ctx, operator, "2031-03")
	if err != nil {
		t.Fatal(err)
	}
	conv := mar(28).Format(time.RFC3339)
	want := strings.Join(domain.TrialAddonReportColumns, ",") + "\n"
	lines := map[string]string{
		a: "2031-03,tenant," + a + ",USD,1,1,500000,4900,1,1,4900,500000,1,1,2,45000,0,false,,trial",
		b: "2031-03,tenant," + b + ",USD,2,2,1000000,9800,0,0,0,0,0,0,0,0,1,true," + conv + ",active",
	}
	if a < b {
		want += lines[a] + "\n" + lines[b] + "\n"
	} else {
		want += lines[b] + "\n" + lines[a] + "\n"
	}
	want += "2031-03,total,,USD,3,3,1500000,14700,1,1,4900,500000,1,1,2,45000,1,1,,\n"
	if string(f.CSV) != want || f.Month != "2031-03" {
		t.Fatalf("report %s:\n%s\nwant:\n%s", f.Month, f.CSV, want)
	}
	var de *domain.DomainError
	if _, err := e.svc.GetTrialAddonReport(ctx, operator, "2031-02"); !asDomain(err, &de) || de.Code != domain.ErrReportNotFound {
		t.Fatalf("unknown month: %v", err)
	}
	if _, err := e.svc.GetTrialAddonReport(ctx, operator, "2031-3"); !asDomain(err, &de) || de.Code != domain.ErrValidation {
		t.Fatalf("bad month: %v", err)
	}
	// billing_system only (§4.3): billing_app has no grant.
	if got := scalar[string](t, `SELECT has_table_privilege('billing_app', 'trial_addon_reports', 'SELECT')::text||'/'||
		has_table_privilege('billing_system', 'trial_addon_reports', 'INSERT')::text||'/'||
		has_table_privilege('billing_system', 'trial_addon_reports', 'UPDATE')::text`); got != "false/true/false" {
		t.Fatalf("grants %s", got)
	}
}
