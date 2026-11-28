package domain

import (
	"bytes"
	"encoding/csv"
	"slices"
	"strconv"
	"time"
)

// The monthly trial add-on report (BL-OQ-32, §8.7, rev 0.77): trial-cost
// review (P-4, P-5g), monthly since the P-4A abuse thresholds, reviewed
// quarterly by Product, Finance, Security and Commercial. Billing's part
// covers trial add-on purchases, refunds, chargebacks, cap overrides (from
// Billing's trial_addon_cap_history, rev 0.78; Audit Log declined a
// cross-tenant read, D-31) and conversion; Usage & Metering supplies
// consumption (UM-4).

// TrialAddonReportRow is one tenant's trial add-on activity in the report
// month, in one currency.
type TrialAddonReportRow struct {
	TenantID             string
	Currency             string
	PurchasesConfirmed   int64 // confirmed_at in the month
	PacksConfirmed       int64
	TokensConfirmed      int64
	AmountConfirmedMinor int64
	PurchasesNotComplete int64 // failed, expired or cancelled; created in the month
	Refunds              int64 // succeeded; created in the month
	RefundedAmountMinor  int64
	RefundedTokens       int64
	DisputesOpened       int64 // provider disputes on a trial purchase's invoice, opened in the month
	ChargebacksLost      int64 // of those disputes (any month), lost with the last update in the month (P-4A)
	// Cap overrides in the month (trial_addon_cap_history, rev 0.78): B-O18
	// changes, the cap they added (sum of positive amount increases, USD
	// minor units), and overrides removed by a conversion.
	OverrideChanges            int64
	OverrideCapAddedMinor      int64
	OverridesRemovedConversion int64
	ConvertedAt                *time.Time // first conversion, as of generation
	Lifecycle                  string     // billing_accounts.iam_lifecycle at generation
}

// TrialAddonReport is one stored month (trial_addon_reports).
type TrialAddonReport struct {
	Month       time.Time // first day of the month, UTC
	GeneratedAt time.Time
	RowCount    int
	Totals      map[string]TrialAddonTotals // by currency
	CSV         []byte
}

// TrialAddonTotals is the report's total row for one currency.
type TrialAddonTotals struct {
	Tenants              int64 `json:"tenants"`
	ConvertedTenants     int64 `json:"converted_tenants"`
	PurchasesConfirmed   int64 `json:"purchases_confirmed"`
	PacksConfirmed       int64 `json:"packs_confirmed"`
	TokensConfirmed      int64 `json:"tokens_confirmed"`
	AmountConfirmedMinor int64 `json:"amount_confirmed_minor"`
	PurchasesNotComplete int64 `json:"purchases_not_completed"`
	Refunds              int64 `json:"refunds"`
	RefundedAmountMinor  int64 `json:"refunded_amount_minor"`
	RefundedTokens       int64 `json:"refunded_tokens"`
	DisputesOpened       int64 `json:"disputes_opened"`
	ChargebacksLost      int64 `json:"chargebacks_lost"`
	// Override metrics (P-4A): override_tenants_total, override_events_total
	// and override_amount_total.
	OverrideTenants            int64 `json:"override_tenants"`
	OverrideChanges            int64 `json:"override_changes"`
	OverrideCapAddedMinor      int64 `json:"override_cap_added_minor"`
	OverridesRemovedConversion int64 `json:"overrides_removed_at_conversion"`
}

// TrialAddonReportColumns is the CSV header (the LLD §8.7 column list).
var TrialAddonReportColumns = []string{
	"report_month", "row_type", "tenant_id", "currency",
	"purchases_confirmed", "packs_confirmed", "tokens_confirmed", "amount_confirmed_minor",
	"purchases_not_completed", "refunds", "refunded_amount_minor", "refunded_tokens",
	"disputes_opened", "chargebacks_lost", "override_changes", "override_cap_added_minor", "overrides_removed_at_conversion",
	"converted", "converted_at", "lifecycle",
}

// ReportMonthLayout is the month format of B-O19's month parameter.
const ReportMonthLayout = "2006-01"

// PreviousReportMonth is the calendar month (UTC) before now's: the month
// the CronJob reports on.
func PreviousReportMonth(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
}

// ParseReportMonth parses B-O19's month (YYYY-MM).
func ParseReportMonth(s string) (time.Time, error) {
	m, err := time.Parse(ReportMonthLayout, s)
	if err != nil || len(s) != len(ReportMonthLayout) {
		return time.Time{}, NewError(ErrValidation, "month must be YYYY-MM").With("field", "month")
	}
	return m, nil
}

// BuildTrialAddonReport renders the month's rows as CSV (RFC 4180): one
// "tenant" row per tenant and currency, then one "total" row per currency.
// Amounts are minor units; nothing is converted between currencies.
func BuildTrialAddonReport(month, generatedAt time.Time, rows []TrialAddonReportRow) (TrialAddonReport, error) {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b TrialAddonReportRow) int {
		if a.TenantID != b.TenantID {
			if a.TenantID < b.TenantID {
				return -1
			}
			return 1
		}
		switch {
		case a.Currency < b.Currency:
			return -1
		case a.Currency > b.Currency:
			return 1
		}
		return 0
	})
	m := month.UTC().Format(ReportMonthLayout)
	totals := map[string]TrialAddonTotals{}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	n := strconv.FormatInt
	write := func(rec []string) { _ = w.Write(rec) } // a bytes.Buffer never fails; Flush reports any error
	write(TrialAddonReportColumns)
	for _, r := range rows {
		converted, at := "false", ""
		if r.ConvertedAt != nil {
			converted, at = "true", r.ConvertedAt.UTC().Format(time.RFC3339)
		}
		write([]string{m, "tenant", r.TenantID, r.Currency,
			n(r.PurchasesConfirmed, 10), n(r.PacksConfirmed, 10), n(r.TokensConfirmed, 10), n(r.AmountConfirmedMinor, 10),
			n(r.PurchasesNotComplete, 10), n(r.Refunds, 10), n(r.RefundedAmountMinor, 10), n(r.RefundedTokens, 10),
			n(r.DisputesOpened, 10), n(r.ChargebacksLost, 10),
			n(r.OverrideChanges, 10), n(r.OverrideCapAddedMinor, 10), n(r.OverridesRemovedConversion, 10), converted, at, r.Lifecycle})
		t := totals[r.Currency]
		t.Tenants++
		if r.ConvertedAt != nil {
			t.ConvertedTenants++
		}
		t.PurchasesConfirmed += r.PurchasesConfirmed
		t.PacksConfirmed += r.PacksConfirmed
		t.TokensConfirmed += r.TokensConfirmed
		t.AmountConfirmedMinor += r.AmountConfirmedMinor
		t.PurchasesNotComplete += r.PurchasesNotComplete
		t.Refunds += r.Refunds
		t.RefundedAmountMinor += r.RefundedAmountMinor
		t.RefundedTokens += r.RefundedTokens
		t.DisputesOpened += r.DisputesOpened
		t.ChargebacksLost += r.ChargebacksLost
		if r.OverrideChanges > 0 {
			t.OverrideTenants++
		}
		t.OverrideChanges += r.OverrideChanges
		t.OverrideCapAddedMinor += r.OverrideCapAddedMinor
		t.OverridesRemovedConversion += r.OverridesRemovedConversion
		totals[r.Currency] = t
	}
	currencies := make([]string, 0, len(totals))
	for c := range totals {
		currencies = append(currencies, c)
	}
	slices.Sort(currencies)
	for _, c := range currencies {
		t := totals[c]
		write([]string{m, "total", "", c,
			n(t.PurchasesConfirmed, 10), n(t.PacksConfirmed, 10), n(t.TokensConfirmed, 10), n(t.AmountConfirmedMinor, 10),
			n(t.PurchasesNotComplete, 10), n(t.Refunds, 10), n(t.RefundedAmountMinor, 10), n(t.RefundedTokens, 10),
			n(t.DisputesOpened, 10), n(t.ChargebacksLost, 10),
			n(t.OverrideChanges, 10), n(t.OverrideCapAddedMinor, 10), n(t.OverridesRemovedConversion, 10), n(t.ConvertedTenants, 10), "", ""})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return TrialAddonReport{}, err
	}
	return TrialAddonReport{Month: month.UTC(), GeneratedAt: generatedAt.UTC(), RowCount: len(rows), Totals: totals, CSV: buf.Bytes()}, nil
}
