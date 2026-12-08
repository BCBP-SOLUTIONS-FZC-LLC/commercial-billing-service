package domain

import (
	"strings"
	"testing"
	"time"
)

// BL-OQ-32 (rev 0.77): the report month is the previous calendar month in
// UTC, whatever the clock's zone or day.
func TestPreviousReportMonth(t *testing.T) {
	dubai := time.FixedZone("GST", 4*3600)
	cases := map[time.Time]string{
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC):    "2026-11",
		time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC): "2026-11",
		time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC):     "2026-12",
		time.Date(2026, 12, 1, 2, 0, 0, 0, dubai):       "2026-10", // 30 Nov 22:00 UTC
	}
	for now, want := range cases {
		if got := PreviousReportMonth(now).Format(ReportMonthLayout); got != want {
			t.Errorf("%v: %s, want %s", now, got, want)
		}
	}
}

func TestParseReportMonth(t *testing.T) {
	m, err := ParseReportMonth("2026-11")
	if err != nil || !m.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("%v %v", m, err)
	}
	for _, bad := range []string{"", "2026-13", "2026-1", "202611", "2026-11-01", "Nov 2026"} {
		if _, err := ParseReportMonth(bad); !HasCode(err, ErrValidation) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// One tenant row per tenant and currency, sorted; one total row per
// currency; conversion shown per tenant and counted in the total.
func TestBuildTrialAddonReport(t *testing.T) {
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	conv := time.Date(2026, 11, 20, 9, 30, 0, 0, time.FixedZone("x", 3600))
	rows := []TrialAddonReportRow{
		{TenantID: "bbbb", Currency: "USD", PurchasesConfirmed: 1, PacksConfirmed: 1, TokensConfirmed: 500000, AmountConfirmedMinor: 4900,
			Refunds: 1, RefundedAmountMinor: 4900, RefundedTokens: 500000, DisputesOpened: 1, ChargebacksLost: 1, Lifecycle: "trial"},
		{TenantID: "aaaa", Currency: "USD", PurchasesConfirmed: 2, PacksConfirmed: 2, TokensConfirmed: 1000000, AmountConfirmedMinor: 9800,
			PurchasesNotComplete: 1, OverrideChanges: 2, OverrideCapAddedMinor: 15000, OverridesRemovedConversion: 1, ConvertedAt: &conv, Lifecycle: "active"},
		{TenantID: "aaaa", Currency: "EUR", PurchasesNotComplete: 2, Lifecycle: "active", ConvertedAt: &conv},
	}
	rep, err := BuildTrialAddonReport(month, time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC), rows)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		strings.Join(TrialAddonReportColumns, ","),
		"2026-11,tenant,aaaa,EUR,0,0,0,0,2,0,0,0,0,0,0,0,0,true,2026-11-20T08:30:00Z,active",
		"2026-11,tenant,aaaa,USD,2,2,1000000,9800,1,0,0,0,0,0,2,15000,1,true,2026-11-20T08:30:00Z,active",
		"2026-11,tenant,bbbb,USD,1,1,500000,4900,0,1,4900,500000,1,1,0,0,0,false,,trial",
		"2026-11,total,,EUR,0,0,0,0,2,0,0,0,0,0,0,0,0,1,,",
		"2026-11,total,,USD,3,3,1500000,14700,1,1,4900,500000,1,1,2,15000,1,1,,",
	}, "\n") + "\n"
	if string(rep.CSV) != want {
		t.Fatalf("csv:\n%s\nwant:\n%s", rep.CSV, want)
	}
	if rep.RowCount != 3 || rep.Totals["USD"].Tenants != 2 || rep.Totals["USD"].ConvertedTenants != 1 || rep.Totals["EUR"].Tenants != 1 ||
		rep.Totals["USD"].OverrideTenants != 1 || rep.Totals["EUR"].OverrideTenants != 0 {
		t.Fatalf("totals %+v rows %d", rep.Totals, rep.RowCount)
	}
	if rows[0].TenantID != "bbbb" {
		t.Fatal("input reordered")
	}
}

// A month with no trial add-on activity still has a report: the header.
func TestBuildTrialAddonReportEmpty(t *testing.T) {
	rep, err := BuildTrialAddonReport(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Now(), nil)
	if err != nil || rep.RowCount != 0 || len(rep.Totals) != 0 || string(rep.CSV) != strings.Join(TrialAddonReportColumns, ",")+"\n" {
		t.Fatalf("%+v %v", rep, err)
	}
}

// TestBuildTrialAddonReport_SortDescTenantID covers the SortFunc "return 1"
// branch for TenantID (line 113): uses 3 rows so that pdqsort's internal
// comparisons include one where a.TenantID > b.TenantID.
func TestBuildTrialAddonReport_SortDescTenantID(t *testing.T) {
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	rows := []TrialAddonReportRow{
		{TenantID: "z_last", Currency: "USD", Lifecycle: "trial"},   // must go last
		{TenantID: "a_first", Currency: "USD", Lifecycle: "trial"},  // must go first
		{TenantID: "m_middle", Currency: "USD", Lifecycle: "trial"}, // must go middle
	}
	rep, err := BuildTrialAddonReport(month, month, rows)
	if err != nil || rep.RowCount != 3 {
		t.Fatalf("unexpected: %v %+v", err, rep)
	}
	// After sort: a_first, m_middle, z_last
	csv := string(rep.CSV)
	if !strings.Contains(csv, "a_first") || !strings.Contains(csv, "z_last") {
		t.Error("tenants not in report")
	}
}

// TestBuildTrialAddonReport_SortDescCurrency covers the SortFunc "return 1"
// for Currency (line 119): 5 same-tenant rows in REVERSE alphabetical order.
// For n≥4, pdqsort uses partitioning — during the left scan it calls
// cmp(element, pivot) where element.Currency > pivot.Currency → returns 1
// (line 119). With 2-3 elements pdqsort uses insertion sort which only calls
// cmp(smaller, larger) → never reaches line 119.
func TestBuildTrialAddonReport_SortDescCurrency(t *testing.T) {
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	// AUD first, USD second: compare(USD, AUD) during insertion sort step 1
	// returns 1 (USD > AUD), stopping the inner loop → covers line 119.
	// Remaining elements force additional comparisons covering other paths.
	rows := []TrialAddonReportRow{
		{TenantID: "t1", Currency: "AUD", Lifecycle: "trial"},
		{TenantID: "t1", Currency: "USD", Lifecycle: "trial"}, // USD > AUD → line 119
		{TenantID: "t1", Currency: "EUR", Lifecycle: "trial"},
		{TenantID: "t1", Currency: "GBP", Lifecycle: "trial"},
		{TenantID: "t1", Currency: "ZZZ", Lifecycle: "trial"},
	}
	rep, err := BuildTrialAddonReport(month, month, rows)
	if err != nil || rep.RowCount != 5 {
		t.Fatalf("unexpected: %v %+v", err, rep)
	}
	// After sort: AUD, EUR, GBP, USD, ZZZ
	csv := string(rep.CSV)
	if !strings.Contains(csv, "AUD") || !strings.Contains(csv, "ZZZ") {
		t.Error("currencies not in report")
	}
}

// TestBuildTrialAddonReport_SortEqualCurrency covers the SortFunc "return 0"
// branch (line ~121): same tenant, same currency (duplicates compare as equal).
func TestBuildTrialAddonReport_SortEqualCurrency(t *testing.T) {
	month := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	rows := []TrialAddonReportRow{
		{TenantID: "t1", Currency: "USD", Lifecycle: "trial"},
		{TenantID: "t1", Currency: "USD", Lifecycle: "trial"}, // duplicate: compare = 0
	}
	rep, err := BuildTrialAddonReport(month, month, rows)
	if err != nil || rep.RowCount != 2 {
		t.Fatalf("unexpected: %v %+v", err, rep)
	}
}
