package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
)

// ReportRepository is port.ReportRepo on the system pool: the monthly trial
// add-on report (BL-OQ-32, §8.7, rev 0.77) reads across tenants as
// billing_system, a path listed in §4.3 (BIL-RLS-3), and stores the report
// in trial_addon_reports (billing_system only).
type ReportRepository struct{ sys *pgcommon.Pool }

var _ port.ReportRepo = (*ReportRepository)(nil)

// NewReportRepository wraps the system pool.
func NewReportRepository(sysPool *pgcommon.Pool) *ReportRepository {
	return &ReportRepository{sys: sysPool}
}

// trialActivitySQL is §8.7's report query over [$1, $2): trial purchases
// confirmed in the month, those that ended without payment (created in the
// month), succeeded refunds of trial purchases, and provider disputes on a
// trial purchase's invoice (opened in the month; lost with the last update
// in the month), and cap overrides from trial_addon_cap_history (rev 0.78;
// caps are USD). Conversion and lifecycle are read as of now.
const trialActivitySQL = `
WITH tp AS (
  SELECT purchase_id, tenant_id, currency, status, pack_quantity, tokens_total, amount_minor, confirmed_at, created_at
  FROM quota_addon_purchases WHERE trial_purchase
), conf AS (
  SELECT tenant_id, currency, count(*) AS n, sum(pack_quantity)::bigint AS packs, sum(tokens_total)::bigint AS tokens, sum(amount_minor)::bigint AS amount
  FROM tp WHERE status = 'confirmed' AND confirmed_at >= $1 AND confirmed_at < $2 GROUP BY tenant_id, currency
), nc AS (
  SELECT tenant_id, currency, count(*) AS n
  FROM tp WHERE status IN ('failed', 'expired', 'cancelled') AND created_at >= $1 AND created_at < $2 GROUP BY tenant_id, currency
), ref AS (
  SELECT r.tenant_id, tp.currency, count(*) AS n, sum(r.amount_minor)::bigint AS amount, coalesce(sum(r.addon_tokens), 0)::bigint AS tokens
  FROM refunds r JOIN tp ON tp.purchase_id = r.addon_purchase_id
  WHERE r.status = 'succeeded' AND r.created_at >= $1 AND r.created_at < $2 GROUP BY r.tenant_id, tp.currency
), dsp AS (
  SELECT d.tenant_id, tp.currency,
         count(DISTINCT d.dispute_id) FILTER (WHERE d.opened_at >= $1 AND d.opened_at < $2) AS opened,
         count(DISTINCT d.dispute_id) FILTER (WHERE d.provider_status = 'lost' AND d.updated_at >= $1 AND d.updated_at < $2) AS lost
  FROM disputes d
  JOIN invoice_links l ON l.invoice_id = d.invoice_id AND l.ref_type = 'quota_addon_purchase'
  JOIN tp ON tp.purchase_id = l.ref_id
  WHERE d.kind = 'dispute' GROUP BY d.tenant_id, tp.currency
), ov AS (
  SELECT tenant_id, 'USD'::char(3) AS currency,
         count(*) FILTER (WHERE source = 'operator') AS changes,
         coalesce(sum(greatest(new_max_amount_minor - old_max_amount_minor, 0)) FILTER (WHERE source = 'operator'), 0)::bigint AS added,
         count(*) FILTER (WHERE source = 'conversion') AS removed
  FROM trial_addon_cap_history WHERE changed_at >= $1 AND changed_at < $2 GROUP BY tenant_id
), k AS (
  SELECT tenant_id, currency FROM conf
  UNION SELECT tenant_id, currency FROM nc
  UNION SELECT tenant_id, currency FROM ref
  UNION SELECT tenant_id, currency FROM dsp WHERE opened > 0 OR lost > 0
  UNION SELECT tenant_id, currency FROM ov
)
SELECT k.tenant_id::text, k.currency::text,
       coalesce(conf.n, 0), coalesce(conf.packs, 0), coalesce(conf.tokens, 0), coalesce(conf.amount, 0),
       coalesce(nc.n, 0), coalesce(ref.n, 0), coalesce(ref.amount, 0), coalesce(ref.tokens, 0),
       coalesce(dsp.opened, 0), coalesce(dsp.lost, 0),
       coalesce(ov.changes, 0), coalesce(ov.added, 0), coalesce(ov.removed, 0),
       (SELECT min(s.converted_at) FROM subscriptions s WHERE s.tenant_id = k.tenant_id),
       coalesce(a.iam_lifecycle::text, '')
FROM k
LEFT JOIN conf ON conf.tenant_id = k.tenant_id AND conf.currency = k.currency
LEFT JOIN nc   ON nc.tenant_id   = k.tenant_id AND nc.currency   = k.currency
LEFT JOIN ref  ON ref.tenant_id  = k.tenant_id AND ref.currency  = k.currency
LEFT JOIN dsp  ON dsp.tenant_id  = k.tenant_id AND dsp.currency  = k.currency
LEFT JOIN ov   ON ov.tenant_id   = k.tenant_id AND ov.currency   = k.currency
LEFT JOIN billing_accounts a ON a.tenant_id = k.tenant_id
ORDER BY k.tenant_id, k.currency`

// TrialAddonActivity implements port.ReportRepo.
func (r *ReportRepository) TrialAddonActivity(ctx context.Context, from, to time.Time) ([]domain.TrialAddonReportRow, error) {
	var out []domain.TrialAddonReportRow
	err := inTx(ctx, r.sys, func(q querier) error {
		rows, err := q.Query(ctx, trialActivitySQL, from, to)
		if err != nil {
			return err
		}
		out, err = collect(rows, func(row pgcommon.Row) (domain.TrialAddonReportRow, error) {
			var x domain.TrialAddonReportRow
			err := row.Scan(&x.TenantID, &x.Currency, &x.PurchasesConfirmed, &x.PacksConfirmed, &x.TokensConfirmed, &x.AmountConfirmedMinor,
				&x.PurchasesNotComplete, &x.Refunds, &x.RefundedAmountMinor, &x.RefundedTokens, &x.DisputesOpened, &x.ChargebacksLost,
				&x.OverrideChanges, &x.OverrideCapAddedMinor, &x.OverridesRemovedConversion, &x.ConvertedAt, &x.Lifecycle)
			return x, err
		})
		return err
	})
	return out, err
}

// TrialAddonReportExists implements port.ReportRepo.
func (r *ReportRepository) TrialAddonReportExists(ctx context.Context, month time.Time) (bool, error) {
	var ok bool
	err := inTx(ctx, r.sys, func(q querier) error {
		return q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM trial_addon_reports WHERE report_month = $1::date)`, monthDate(month)).Scan(&ok)
	})
	return ok, err
}

// SaveTrialAddonReport implements port.ReportRepo: inserted once per month.
func (r *ReportRepository) SaveTrialAddonReport(ctx context.Context, rep domain.TrialAddonReport) (bool, error) {
	totals, err := json.Marshal(rep.Totals)
	if err != nil {
		return false, err
	}
	var n int64
	err = inTx(ctx, r.sys, func(q querier) error {
		tag, err := q.Exec(ctx, `INSERT INTO trial_addon_reports (report_month, generated_at, row_count, totals, csv)
			VALUES ($1::date, $2, $3, $4::jsonb, $5) ON CONFLICT (report_month) DO NOTHING`,
			monthDate(rep.Month), rep.GeneratedAt, rep.RowCount, string(totals), string(rep.CSV))
		n = tag.RowsAffected()
		return err
	})
	return n == 1, err
}

// TrialAddonReport implements port.ReportRepo.
func (r *ReportRepository) TrialAddonReport(ctx context.Context, month time.Time) (domain.TrialAddonReport, bool, error) {
	var rep domain.TrialAddonReport
	err := inTx(ctx, r.sys, func(q querier) error {
		var totals, csv string
		if err := q.QueryRow(ctx, `SELECT report_month::timestamp, generated_at, row_count, totals::text, csv
			FROM trial_addon_reports WHERE report_month = $1::date`, monthDate(month)).
			Scan(&rep.Month, &rep.GeneratedAt, &rep.RowCount, &totals, &csv); err != nil {
			return err
		}
		rep.CSV = []byte(csv)
		return json.Unmarshal([]byte(totals), &rep.Totals)
	})
	if errors.Is(err, pgcommon.ErrNoRows) {
		return domain.TrialAddonReport{}, false, nil
	}
	return rep, err == nil, err
}

// monthDate is the month's first day as a date literal, so the session
// time zone never moves it.
func monthDate(m time.Time) string { return m.UTC().Format(time.DateOnly) }
