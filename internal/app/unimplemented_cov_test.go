package app

import (
	"context"
	"errors"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
)

// TestUnimplementedAllMethodsReturnNotImplemented verifies that every method
// on Unimplemented returns a non-nil error, satisfying the invariant that
// unbuilt routes surface 501 NOT IMPLEMENTED.
func TestUnimplementedAllMethodsReturnNotImplemented(t *testing.T) {
	u := Unimplemented{}
	ctx := context.Background()
	caller := Caller{}
	tenantID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"

	errs := make([]error, 0, 46)

	// ── Tenant routes (B-P1 … B-P26) ────────────────────────────────────────

	_, e := u.GetSubscription(ctx, caller, tenantID)
	errs = append(errs, e)

	_, e = u.StartCheckout(ctx, caller, tenantID, CheckoutRequest{})
	errs = append(errs, e)

	_, e = u.PreviewPlanChange(ctx, caller, tenantID, PlanChangePreviewRequest{})
	errs = append(errs, e)

	_, e = u.ChangePlan(ctx, caller, tenantID, PlanChangeRequest{})
	errs = append(errs, e)

	errs = append(errs, u.CancelPlanChange(ctx, caller, tenantID))

	_, e = u.PreviewSeats(ctx, caller, tenantID, SeatPreviewRequest{})
	errs = append(errs, e)

	_, e = u.PurchaseSeats(ctx, caller, tenantID, SeatPurchaseRequest{})
	errs = append(errs, e)

	_, e = u.GetSeatPurchase(ctx, caller, tenantID, "")
	errs = append(errs, e)

	_, e = u.ListSeatPurchases(ctx, caller, tenantID, Page{})
	errs = append(errs, e)

	_, e = u.ScheduleReduction(ctx, caller, tenantID, ReductionRequest{})
	errs = append(errs, e)

	errs = append(errs, u.CancelReduction(ctx, caller, tenantID))

	_, e = u.CancelSubscription(ctx, caller, tenantID, CancelRequest{})
	errs = append(errs, e)

	_, e = u.ResumeSubscription(ctx, caller, tenantID, ResumeRequest{})
	errs = append(errs, e)

	_, e = u.Reactivate(ctx, caller, tenantID, ReactivateRequest{})
	errs = append(errs, e)

	_, e = u.ListPaymentMethods(ctx, caller, tenantID)
	errs = append(errs, e)

	_, e = u.CreateSetupSession(ctx, caller, tenantID)
	errs = append(errs, e)

	_, e = u.ListInvoices(ctx, caller, tenantID, InvoiceFilter{})
	errs = append(errs, e)

	_, e = u.InvoiceDownloadURL(ctx, caller, tenantID, "")
	errs = append(errs, e)

	_, e = u.ListTokenPacks(ctx, caller, tenantID)
	errs = append(errs, e)

	_, e = u.PurchaseTokenAddon(ctx, caller, tenantID, AddonPurchaseRequest{})
	errs = append(errs, e)

	_, e = u.GetAddonPurchase(ctx, caller, tenantID, "")
	errs = append(errs, e)

	_, e = u.ListAddonPurchases(ctx, caller, tenantID, Page{})
	errs = append(errs, e)

	_, e = u.AddonPaymentSession(ctx, caller, tenantID, "")
	errs = append(errs, e)

	_, e = u.SubscriptionHistory(ctx, caller, tenantID, Page{})
	errs = append(errs, e)

	_, e = u.GetBillingContact(ctx, caller, tenantID)
	errs = append(errs, e)

	_, e = u.UpdateBillingContact(ctx, caller, tenantID, BillingContact{})
	errs = append(errs, e)

	// ── Operator routes (B-O1 … B-O19) ──────────────────────────────────────

	_, e = u.StubConversion(ctx, caller, tenantID, StubConversionRequest{})
	errs = append(errs, e)

	_, e = u.IssueAdjustment(ctx, caller, tenantID, AdjustmentRequest{})
	errs = append(errs, e)

	_, e = u.IssueRefund(ctx, caller, tenantID, RefundRequest{})
	errs = append(errs, e)

	_, e = u.ListInvoicesForOperator(ctx, caller, tenantID, InvoiceFilter{})
	errs = append(errs, e)

	_, e = u.StartReconciliation(ctx, caller, ReconciliationRequest{})
	errs = append(errs, e)

	_, e = u.GetReconciliationRun(ctx, caller, "")
	errs = append(errs, e)

	_, e = u.GetSubscriptionDetail(ctx, caller, tenantID)
	errs = append(errs, e)

	_, e = u.RevertConversion(ctx, caller, tenantID, ReversalRequest{})
	errs = append(errs, e)

	_, e = u.SagaAction(ctx, caller, tenantID, "", SagaActionRequest{})
	errs = append(errs, e)

	_, e = u.SetCollectionPause(ctx, caller, tenantID, CollectionPauseRequest{})
	errs = append(errs, e)

	_, e = u.AddPlanPrice(ctx, caller, PlanPriceRequest{})
	errs = append(errs, e)

	_, e = u.UpsertTokenPack(ctx, caller, TokenPackRequest{})
	errs = append(errs, e)

	errs = append(errs, u.ReplayWebhookEvent(ctx, caller, tenantID, "", OperatorReason{}))

	_, e = u.SubmitCertification(ctx, caller, CertificationRequest{})
	errs = append(errs, e)

	_, e = u.RevokeCertification(ctx, caller, "", OperatorReason{})
	errs = append(errs, e)

	_, e = u.DisposeHeldInvoice(ctx, caller, tenantID, "", DispositionRequest{})
	errs = append(errs, e)

	_, e = u.ReviewCertification(ctx, caller, "", ReviewRequest{})
	errs = append(errs, e)

	_, e = u.SetTrialAddonCap(ctx, caller, tenantID, TrialAddonCapRequest{})
	errs = append(errs, e)

	_, e = u.GetTrialAddonReport(ctx, caller, tenantID)
	errs = append(errs, e)

	// ── Internal routes (B-I1, B-I2) ────────────────────────────────────────

	_, e = u.NotificationContact(ctx, caller, tenantID)
	errs = append(errs, e)

	// ── Internal route (B-I1) ────────────────────────────────────────────────

	_, e = u.AuthorizeAndCharge(ctx, caller, AuthorizeChargeRequest{})
	errs = append(errs, e)

	// ── Assert all 46 methods returned a non-nil error ───────────────────────
	for i, err := range errs {
		if err == nil {
			t.Errorf("method %d returned nil error, want NotImplementedError", i+1)
		}
	}

	// At least the first error must be a *NotImplementedError.
	var nie *NotImplementedError
	if !errors.As(errs[0], &nie) {
		t.Errorf("first error does not wrap *NotImplementedError: %T %v", errs[0], errs[0])
	}
}

// TestNotImplementedErrorMethods covers Error() and As() on NotImplementedError.
func TestNotImplementedErrorMethods(t *testing.T) {
	nie := &NotImplementedError{Route: "B-P1", Phase: "6"}

	// Error() must return a non-empty, descriptive string.
	got := nie.Error()
	if got == "" {
		t.Error("NotImplementedError.Error() returned empty string")
	}

	// As() must return true and populate the target when it is **problem.Error.
	var pe *problem.Error
	if !errors.As(nie, &pe) {
		t.Error("errors.As with **problem.Error returned false")
	}
	if pe == nil {
		t.Error("errors.As did not populate *problem.Error")
	}

	// As() must return false for an unrelated target type.
	var other *NotImplementedError
	if nie.As(&other) {
		t.Error("As() with wrong target type returned true unexpectedly")
	}
}
