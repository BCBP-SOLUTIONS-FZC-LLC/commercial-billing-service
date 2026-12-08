# Billing Service — Error Catalog

All error responses use `Content-Type: application/problem+json` (RFC 9457). Every response includes `type`, `title`, `status`, `detail`, `instance`, `code`, `traceId`, and `tenantId` (tenant-scoped routes only). Field-validation errors additionally include an `errors` array.

Error codes are frozen once published (CD-31). The Go constants live in `internal/domain/errors.go`; the RFC 9457 type registrations in `internal/domain/problem.go`.

---

## 400 Bad Request

| Code | Type URI | Meaning |
|---|---|---|
| `VALIDATION_ERROR` | `https://errors.bcbpsolutions.com/commercial/validation-error` | One or more request fields failed binding or validation. The `errors` array lists each offending field, its code, and a human-readable message. |
| `TENANT_MISMATCH` | `https://errors.bcbpsolutions.com/commercial/tenant-mismatch` | The tenant ID in the URL path does not match the authenticated tenant identity from the gateway headers. |
| `INVALID_SIGNATURE` | `https://errors.bcbpsolutions.com/commercial/invalid-signature` | The provider webhook signature did not verify (bad secret, replay outside tolerance, or wrong live-mode flag). |

---

## 402 Payment Required

| Code | Type URI | Meaning |
|---|---|---|
| `PAYMENT_DECLINED` | `https://errors.bcbpsolutions.com/commercial/payment-declined` | The payment provider declined the charge. The `detail` contains the decline reason safe for display; no card data is included. |
| `PAYMENT_ACTION_REQUIRED` | `https://errors.bcbpsolutions.com/commercial/payment-action-required` | The payment requires additional customer action (e.g., 3-D Secure authentication). The `clientSecret` extension holds the action token; it is returned only in this synchronous response and never stored. |

---

## 403 Forbidden

| Code | Type URI | Meaning |
|---|---|---|
| `INSUFFICIENT_PERMISSION` | `https://errors.bcbpsolutions.com/commercial/insufficient-permission` | The caller is authenticated but lacks the required billing permission for this operation (e.g., `billing.admin` required). |
| `INSUFFICIENT_ROLE` | `https://errors.bcbpsolutions.com/commercial/insufficient-role` | The caller is authenticated but lacks the required tenant role (e.g., `owner` or `admin`) for this operation. |

---

## 404 Not Found

| Code | Type URI | Meaning |
|---|---|---|
| `SUBSCRIPTION_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/subscription-not-found` | The tenant has no subscription, or the referenced subscription does not exist. |
| `PURCHASE_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/purchase-not-found` | The referenced purchase (seat or add-on) does not exist for this tenant. |
| `INVOICE_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/invoice-not-found` | The referenced invoice does not exist for this tenant. |
| `SAGA_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/saga-not-found` | The referenced conversion saga does not exist for this tenant. |
| `SCHEDULE_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/schedule-not-found` | The referenced plan-change schedule does not exist for this tenant. |
| `PLAN_CHANGE_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/plan-change-not-found` | The referenced plan change does not exist for this tenant. |
| `RUN_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/run-not-found` | The referenced operator job run does not exist. |
| `LEDGER_EVENT_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/ledger-event-not-found` | The referenced payment-event ledger entry does not exist. |
| `CERTIFICATION_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/certification-not-found` | The referenced provider adapter certification does not exist. |
| `REPORT_NOT_FOUND` | `https://errors.bcbpsolutions.com/commercial/report-not-found` | The requested operator report does not exist or has not been generated yet. |

---

## 409 Conflict

Returned when valid input conflicts with current billing state. Clients should read the code and present an appropriate message rather than retrying blindly. `REQUEST_IN_PROGRESS` and `CONCURRENT_UPDATE` are safe to retry after the `Retry-After` interval.

| Code | Type URI | Meaning |
|---|---|---|
| `SUBSCRIPTION_ALREADY_EXISTS` | `https://errors.bcbpsolutions.com/commercial/subscription-already-exists` | The tenant already has a non-ended subscription. At most one is permitted (`BIL-SUB-3`). |
| `SUBSCRIPTION_REQUIRED` | `https://errors.bcbpsolutions.com/commercial/subscription-required` | The operation requires an active subscription, but the tenant has none. |
| `SUBSCRIPTION_NOT_ACTIVE` | `https://errors.bcbpsolutions.com/commercial/subscription-not-active` | The operation requires an active subscription, but the current state is not `active`. |
| `SUBSCRIPTION_NOT_LAPSED` | `https://errors.bcbpsolutions.com/commercial/subscription-not-lapsed` | The operation (e.g., reactivation) requires the subscription to be in `lapsed` state. |
| `SUBSCRIPTION_ENDING` | `https://errors.bcbpsolutions.com/commercial/subscription-ending` | The subscription is scheduled to end at the current period boundary and cannot be modified in this way. |
| `ACCOUNT_CLOSED` | `https://errors.bcbpsolutions.com/commercial/account-closed` | The tenant's billing account is closed; no further charges can be initiated. |
| `COLLECTION_PAUSED` | `https://errors.bcbpsolutions.com/commercial/collection-paused` | Automatic collection is paused for this tenant (operator-suspended); the operation cannot proceed. |
| `INVOICE_NOT_HELD` | `https://errors.bcbpsolutions.com/commercial/invoice-not-held` | The invoice is not in `held` state and cannot be finalized or released in its current state. |
| `PLAN_CHANGE_BLOCKED` | `https://errors.bcbpsolutions.com/commercial/plan-change-blocked` | A plan change cannot be scheduled because a conflicting change or condition is in effect. |
| `PLAN_CHANGE_PENDING` | `https://errors.bcbpsolutions.com/commercial/plan-change-pending` | A plan change is already scheduled; cancel it before scheduling a new one. |
| `SAME_PLAN` | `https://errors.bcbpsolutions.com/commercial/same-plan` | The requested plan is the same as the current plan; no change is needed. |
| `TENANT_NOT_KNOWN_TO_IAM` | `https://errors.bcbpsolutions.com/commercial/tenant-not-known-to-iam` | IAM Core has no record of this tenant; the billing operation cannot proceed. |
| `SEAT_PURCHASE_IN_PROGRESS` | `https://errors.bcbpsolutions.com/commercial/seat-purchase-in-progress` | A seat purchase is already in progress for this tenant; wait for it to complete before starting another. |
| `PREVIEW_STALE` | `https://errors.bcbpsolutions.com/commercial/preview-stale` | The checkout preview token is no longer current; regenerate the preview and re-submit. |
| `SCHEDULE_BEING_APPLIED` | `https://errors.bcbpsolutions.com/commercial/schedule-being-applied` | The plan-change schedule is currently being applied and cannot be modified. |
| `SCHEDULE_ALREADY_APPLIED` | `https://errors.bcbpsolutions.com/commercial/schedule-already-applied` | The plan-change schedule has already been applied. |
| `ADDON_NOT_ELIGIBLE` | `https://errors.bcbpsolutions.com/commercial/addon-not-eligible` | The tenant's current plan does not allow this add-on. |
| `ADDON_NOT_AVAILABLE` | `https://errors.bcbpsolutions.com/commercial/addon-not-available` | The add-on is not available in this tenant's region or at this time. |
| `ADDON_CAP_REACHED` | `https://errors.bcbpsolutions.com/commercial/addon-cap-reached` | The add-on purchase limit for this tenant has been reached. |
| `PURCHASE_NOT_AWAITING_PAYMENT` | `https://errors.bcbpsolutions.com/commercial/purchase-not-awaiting-payment` | The purchase is not in the `awaiting_payment` state required for this action. |
| `PROVIDER_OPERATION_UNSUPPORTED` | `https://errors.bcbpsolutions.com/commercial/provider-operation-unsupported` | The active payment provider does not support this operation (e.g., `manual` provider does not support refunds). |
| `INVOICE_NOT_FINALISED` | `https://errors.bcbpsolutions.com/commercial/invoice-not-finalised` | The invoice must be in `finalised` state for this operation, but it is not. |
| `OPTIMISTIC_LOCK_CONFLICT` | `https://errors.bcbpsolutions.com/commercial/optimistic-lock-conflict` | The resource version does not match; another request modified it since the caller last read it. Re-read and retry. |
| `CONCURRENT_UPDATE` | `https://errors.bcbpsolutions.com/commercial/concurrent-update` | A concurrent write for this tenant was detected. Retry after the `Retry-After` interval. |
| `REQUEST_IN_PROGRESS` | `https://errors.bcbpsolutions.com/commercial/request-in-progress` | Another request for this tenant is currently being processed. Retry after the `Retry-After` interval (typically 1–5 s). |
| `REVERT_WINDOW_EXPIRED` | `https://errors.bcbpsolutions.com/commercial/revert-window-expired` | The revert window for this operation has closed; the change cannot be undone through this endpoint. |
| `SAGA_ALREADY_CONFIRMED` | `https://errors.bcbpsolutions.com/commercial/saga-already-confirmed` | The conversion saga has already been confirmed and cannot be re-confirmed. |
| `RECONCILIATION_RUNNING` | `https://errors.bcbpsolutions.com/commercial/reconciliation-running` | A reconciliation job is currently running for this tenant; the operation cannot proceed until it completes. |
| `PRICE_OVERLAP` | `https://errors.bcbpsolutions.com/commercial/price-overlap` | The price schedule overlaps with an existing price entry for the same interval. |
| `CERTIFICATION_EXISTS` | `https://errors.bcbpsolutions.com/commercial/certification-exists` | A certification already exists for this provider adapter version. |
| `CERTIFICATION_NOT_ACTIVE` | `https://errors.bcbpsolutions.com/commercial/certification-not-active` | The certification is not in `active` state and cannot be used for this operation. |
| `CERTIFICATION_NOT_PENDING` | `https://errors.bcbpsolutions.com/commercial/certification-not-pending` | The certification is not in `pending` state; only pending certifications can be reviewed. |

---

## 410 Gone

| Code | Type URI | Meaning |
|---|---|---|
| `CHARGE_EXPIRED` | `https://errors.bcbpsolutions.com/commercial/charge-expired` | The charge token or payment intent has expired; start a new checkout flow. |
| `PREVIEW_EXPIRED` | `https://errors.bcbpsolutions.com/commercial/preview-expired` | The checkout preview has expired; regenerate it and re-submit. |

---

## 413 Payload Too Large

| Code | Type URI | Meaning |
|---|---|---|
| `PAYLOAD_TOO_LARGE` | `https://errors.bcbpsolutions.com/commercial/payload-too-large` | The request body exceeds the maximum allowed size for this endpoint. |

---

## 415 Unsupported Media Type

| Code | Type URI | Meaning |
|---|---|---|
| `UNSUPPORTED_MEDIA_TYPE` | `https://errors.bcbpsolutions.com/commercial/unsupported-media-type` | The request `Content-Type` is not accepted; use `application/json`. |

---

## 422 Unprocessable Entity

Returned for valid, well-formed requests that cannot be processed because of a business-rule or data-integrity constraint.

| Code | Type URI | Meaning |
|---|---|---|
| `IDEMPOTENCY_KEY_REUSED` | `https://errors.bcbpsolutions.com/commercial/idempotency-key-reused` | The `Idempotency-Key` was used for a previous request with a different payload; a key may not be reused with different input. |
| `PRICE_NOT_AVAILABLE` | `https://errors.bcbpsolutions.com/commercial/price-not-available` | The requested price is no longer available (e.g., the plan tier was retired). |
| `SEATS_BELOW_IN_USE` | `https://errors.bcbpsolutions.com/commercial/seats-below-in-use` | The requested seat count is below the number of seats currently in use; free seats before reducing. |
| `TARGET_NOT_BELOW_CURRENT` | `https://errors.bcbpsolutions.com/commercial/target-not-below-current` | The requested value is not below the current value; a downgrade operation requires a strictly lower target. |
| `TERMS_NOT_ACCEPTED` | `https://errors.bcbpsolutions.com/commercial/terms-not-accepted` | The subscriber has not accepted the required terms of service for this plan or add-on. |
| `CURRENCY_MISMATCH` | `https://errors.bcbpsolutions.com/commercial/currency-mismatch` | The currency in the request does not match the subscription's billing currency. |
| `REFUND_EXCEEDS_PAID` | `https://errors.bcbpsolutions.com/commercial/refund-exceeds-paid` | The requested refund amount exceeds the amount already paid on the invoice. |
| `ADDON_REFUND_CATEGORY` | `https://errors.bcbpsolutions.com/commercial/addon-refund-category` | Add-on purchases cannot be refunded through this endpoint; use the add-on refund route. |
| `PROVIDER_PRICE_MISMATCH` | `https://errors.bcbpsolutions.com/commercial/provider-price-mismatch` | The price on the provider's side does not match the price recorded in Billing; a manual reconciliation is needed. |
| `SUITE_VERSION_MISMATCH` | `https://errors.bcbpsolutions.com/commercial/suite-version-mismatch` | The suite version in the request does not match the current subscription suite version. |
| `CERTIFICATION_INCOMPLETE` | `https://errors.bcbpsolutions.com/commercial/certification-incomplete` | The certification record is missing required test results and cannot be approved. |
| `SELF_REVIEW_NOT_ALLOWED` | `https://errors.bcbpsolutions.com/commercial/self-review-not-allowed` | The reviewer cannot be the same person who submitted the certification (`BIL-PROV-2`). |

---

## 500 Internal Server Error

| Code | Type URI | Meaning |
|---|---|---|
| `INTERNAL` | `https://errors.bcbpsolutions.com/commercial/internal` | An unexpected error occurred. The `detail` is a generic message; no internal information is exposed. The `traceId` can be used to correlate logs. |

---

## 503 Service Unavailable

Returned when a required dependency is unreachable. Clients should apply exponential back-off and retry.

| Code | Type URI | Meaning |
|---|---|---|
| `PROVIDER_UNAVAILABLE` | `https://errors.bcbpsolutions.com/commercial/provider-unavailable` | The payment provider (Stripe or manual) is not responding or returned an unexpected error. |
| `PROVIDER_NOT_ENABLED` | `https://errors.bcbpsolutions.com/commercial/provider-not-enabled` | No payment provider is enabled for this environment; operator configuration is required. |
| `IAM_UNAVAILABLE` | `https://errors.bcbpsolutions.com/commercial/iam-unavailable` | IAM Core (Org & Membership) is not responding. |
| `ENTITLEMENTS_UNAVAILABLE` | `https://errors.bcbpsolutions.com/commercial/entitlements-unavailable` | The Entitlements service is not responding. |
| `DB_UNAVAILABLE` | `https://errors.bcbpsolutions.com/commercial/db-unavailable` | The Billing database is not reachable. |
| `REQUEST_TIMEOUT` | `https://errors.bcbpsolutions.com/commercial/request-timeout` | The request exceeded the server-side deadline (default 30 s). |

---

## Response shape

```json
{
  "type":     "https://errors.bcbpsolutions.com/commercial/subscription-not-found",
  "title":    "Subscription not found",
  "status":   404,
  "detail":   "Tenant acme has no active subscription.",
  "instance": "/api/v1/tenants/acme/billing/subscription",
  "code":     "SUBSCRIPTION_NOT_FOUND",
  "traceId":  "4bf92f3577b34da6a3ce929d0e0e4736",
  "tenantId": "acme"
}
```

Validation failure (400) additionally includes:

```json
{
  "type":    "https://errors.bcbpsolutions.com/commercial/validation-error",
  "title":   "Validation error",
  "status":  400,
  "detail":  "One or more fields failed validation.",
  "instance": "/api/v1/tenants/acme/billing/subscription/checkout",
  "code":    "VALIDATION_ERROR",
  "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
  "tenantId": "acme",
  "errors": [
    { "field": "planId",   "code": "REQUIRED", "message": "planId is required" },
    { "field": "seats",    "code": "MIN",       "message": "seats must be at least 1" }
  ]
}
```

---

## Implementation notes

- Error formatting, `Content-Type: application/problem+json`, `traceId`/`tenantId`/`instance` enrichment, structured error logging, and panic recovery are all handled by **`platform-gincommon`** (`BIL-API-6`). Services must not construct problem bodies directly.
- The Go constants (`ErrSubscriptionNotFound`, etc.) are in `internal/domain/errors.go`. The RFC 9457 type registrations (`problem.MustType`) are in `internal/domain/problem.go`.
- The OpenAPI document (`docs/swagger/openapi.json`) declares `application/problem+json` for every error response and references the shared `ProblemDetails` and `ValidationError` schemas from `platform-gincommon`.
