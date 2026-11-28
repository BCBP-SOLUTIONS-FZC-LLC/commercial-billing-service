# Consumer schemas of billing.events

Copies of the consumed-schema extracts that subscribers of `billing-events`
embed and validate against. `billing_events_test.go` checks that every payload
Billing produces passes them, so a consumer that tightens its schema is caught
here before it breaks delivery. Refresh them when a consumer's schema changes,
and record the source commit below.

| Directory | Source | Commit |
|---|---|---|
| `iam-org-membership/` (Core, `billing-orgm-q`) | `internal/adapter/outbound/eventbus/schemas/tenant_*.json` | `234bd54` (main; content unchanged since `5a643fb`) |
| `iam-audit-log/` (`billing-audit-q`, AL-5) | `internal/eventschema/billing_audit_*.json`; `api/taxonomy.json` (AL-5 entry types, checked by `audit_taxonomy_test.go`) | `v0.4.0` = `0678f22` (released 2026-11-29; taxonomy identical to `61e112c`, PR #29, which adds `billing.trial_addon_cap.changed`; event schemas unchanged since `0e12f2c`) |
| `iam-realm-provisioner/` (`billing-realm-q`) | `internal/eventschema/billing_tenant_reactivated.json` | `d3f4e3c` (main; content unchanged since `0e26906`) |
| `commercial-entitlements/` (`billing-entitlements-q`) | `commercial-entitlements-service` `internal/adapter/outbound/eventbus/schemas/inbound_tenant_quota_add_on_changed.json` and `inbound_billing_tenant_{plan_changed,subscription_cancelled,reactivated}.json`; consumer structs mirrored in `entitlements_addon_test.go` from `internal/core/domain/event.go` and `entitlement.go` | `abbe61b` (main, PR #11, re-checked 2026-11-29; no contract change since `d4def73`, PR #9, apart from a comment; the four schema files are unchanged since `52d7ac6`, PR #4, and the add-on schema since `dc9b654`; the refund struct's `billing_ref` is `uuid.UUID` since `e18c0e6`) |

Entitlements validates Billing's events per queue (`ValidateConsumed`, B-4):
on `billing-entitlements-q` the add-on schema plus one schema each for
`TenantPlanChanged`, `TenantSubscriptionCancelled` and `TenantReactivated`.
Those three are identical to Billing's own schemas except for `title` today;
they are vendored so that a tightening on Entitlements' side fails here. The
add-on schema's `reason` enum (`purchase`, `refund`) is enforced there, so a new
reason needs a schema change on both sides first. AuthZ Enrichment and
Notification publish no consumed schema. Add them here when they do.

`entitlements_addon_test.go` also checks schema compatibility both ways and
that every produced add-on payload decodes into Entitlements' inbound structs.
When Entitlements changes `event.go` or `billingResourceKeys`, update the
mirrors there too. The `Contract (live consumers)` workflow runs the suite daily
against the schema on Entitlements' `main` (`CONTRACT_CONSUMERS_DIR`).
