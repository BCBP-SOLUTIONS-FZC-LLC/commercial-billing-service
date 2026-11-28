package http

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

type reportOperator struct {
	app.Unimplemented
	month string
}

func (o *reportOperator) GetTrialAddonReport(_ context.Context, _ app.Caller, month string) (app.TrialAddonReportFile, error) {
	o.month = month
	if month == "2026-10" {
		return app.TrialAddonReportFile{}, domain.NewError(domain.ErrReportNotFound, "no trial add-on report for this month")
	}
	return app.TrialAddonReportFile{Month: month, GeneratedAt: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC), CSV: []byte("report_month,row_type\n")}, nil
}

// B-O19 (rev 0.77): the stored CSV with its media type and file name; the
// month is required; an unknown month is 404 REPORT_NOT_FOUND.
func TestTrialAddonReportRoute(t *testing.T) {
	op := &reportOperator{}
	api := &APIConfig{Tenant: &recorder{}, Internal: &recorder{}, Operator: op, Idem: &Idempotency{Repo: newMemIdem(), Tx: passTx{}, TTL: time.Hour, Lock: time.Second},
		OperatorPathLive: true}
	r := NewRouter(RouterConfig{GinConfig: testGin(), Routes: []func(gin.IRouter){api.Register}})
	path := "/api/v1/operator/billing/reports/trial-addons"
	who := identity(tenantA, "platform_operator")
	w := do(r, req{"GET", path + "?month=2026-11", "", who})
	if w.Code != 200 || op.month != "2026-11" || w.Body.String() != "report_month,row_type\n" {
		t.Fatalf("%d %q %s", w.Code, op.month, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("content type %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `attachment; filename="trial-addon-report-2026-11.csv"` {
		t.Errorf("disposition %q", cd)
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Last-Modified") != "Tue, 01 Dec 2026 06:00:00 GMT" {
		t.Errorf("headers %v", w.Header())
	}
	if w := do(r, req{"GET", path, "", who}); w.Code != 400 || errorCode(w) != "VALIDATION_ERROR" {
		t.Errorf("no month: %d", w.Code)
	}
	if w := do(r, req{"GET", path + "?month=2026-10", "", who}); w.Code != 404 || errorCode(w) != "REPORT_NOT_FOUND" {
		t.Errorf("unknown month: %d %s", w.Code, w.Body.String())
	}
	if w := do(r, req{"GET", path + "?month=2026-11", "", identity(tenantA, "tenant_owner")}); w.Code != 403 {
		t.Errorf("tenant role: %d", w.Code)
	}
}
