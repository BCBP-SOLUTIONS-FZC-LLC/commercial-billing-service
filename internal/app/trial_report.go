package app

import (
	"context"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/app/port"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service/internal/domain"
)

// ── trial-addon-report (BL-OQ-32, §8.7, §13.2; rev 0.77) ─────────────────

// RunTrialAddonReport builds the previous calendar month's (UTC) trial
// add-on report once and stores it for B-O19. It runs daily: the first run
// of a month writes the report, later runs find it stored and do nothing,
// so a failed run is retried the next day. The read is cross-tenant on the
// system pool (§4.3, BIL-RLS-3); the report and its
// commercial.cross_tenant_job.ran entry commit together as billing_system.
func (s *Service) RunTrialAddonReport(ctx context.Context) (JobResult, error) {
	month := domain.PreviousReportMonth(s.now())
	stored, err := s.Reports.TrialAddonReportExists(ctx, month)
	if err != nil || stored {
		return JobResult{}, err
	}
	rows, err := s.Reports.TrialAddonActivity(ctx, month, month.AddDate(0, 1, 0))
	if err != nil {
		return JobResult{}, err
	}
	rep, err := domain.BuildTrialAddonReport(month, s.now(), rows)
	if err != nil {
		return JobResult{}, err
	}
	key := month.Format(domain.ReportMonthLayout)
	err = s.SysTx.RunInSystemTx(ctx, func(ctx context.Context) error {
		inserted, err := s.Reports.SaveTrialAddonReport(ctx, rep)
		if err != nil || !inserted {
			return err // another run stored it first
		}
		return s.platformAudit(ctx, port.AuditEntry{EntryType: "commercial.cross_tenant_job.ran", Action: "trial-addon-report.completed",
			TargetType: "trial_addon_report", TargetID: key, SourceEventType: "TrialAddonReportGenerated", NaturalID: key,
			OccurredAt: rep.GeneratedAt, UserAgent: "commercial-billing/job:trial-addon-report",
			Metadata: map[string]any{"report_month": key, "tenant_rows": rep.RowCount, "totals": rep.Totals}})
	})
	if err != nil {
		return JobResult{}, err
	}
	return JobResult{Handled: 1}, nil
}

// GetTrialAddonReport is B-O19: one stored month's CSV.
func (s *Service) GetTrialAddonReport(ctx context.Context, _ Caller, month string) (TrialAddonReportFile, error) {
	m, err := domain.ParseReportMonth(month)
	if err != nil {
		return TrialAddonReportFile{}, err
	}
	rep, found, err := s.Reports.TrialAddonReport(ctx, m)
	if err != nil {
		return TrialAddonReportFile{}, err
	}
	if !found {
		return TrialAddonReportFile{}, domain.NewError(domain.ErrReportNotFound, "no trial add-on report for this month").With("month", month)
	}
	return TrialAddonReportFile{Month: m.Format(domain.ReportMonthLayout), GeneratedAt: rep.GeneratedAt.UTC().Truncate(time.Second), CSV: rep.CSV}, nil
}
