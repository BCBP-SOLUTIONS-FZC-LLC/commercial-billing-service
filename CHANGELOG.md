# Changelog

All notable changes to this service are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versioning follows SemVer.

This service has never been deployed to any environment, and there is no released version yet, so everything is under `[Unreleased]`. Each entry names the date and the LLD revision that records it ([`docs/lld/commercial-lld-billing-service.md`](docs/lld/commercial-lld-billing-service.md), revision history at the top). The LLD keeps the full decision history, and `git log` the commit-by-commit build. The first entry below describes the service as it exists, and the entries after it record changes since the build.

## [Unreleased]

### Security (2026-12-10 — Go 1.27.4 → 1.27.5; CVE-2026-97053 and CVE-2026-97047)

- **Go 1.27.5** (`go.mod`, Dockerfile builder `golang:1.27.5-alpine`). Go 1.27.5 fixes CVE-2026-97053 (net/http). No API, contract, schema or behaviour change.
- **CVE-2026-97047 suppressed** (`.trivyignore`). `net/http/httputil.ReverseProxy` excessive-CPU — no patch in Go 1.27.x; `commercial-billing` never imports `net/http/httputil`. Review date: 2027-03-10.

### Docs (2026-12-10 — HLD v0.70–v0.73 impact check; config dev-key exception; open items AZ-2 and BL-OQ-31 c closed, LLD rev 0.88)

- **Base HLD bumped v0.69 → v0.73.** HLD v0.70–v0.73 checked for Billing impact: v0.70 (Entitlements PR confirmations), v0.71 (trial add-on forfeiture and B-O18 "raise or lower" wording, already applied in rev 0.76), v0.72 (Envoy rate-limit explicit, no Billing change), v0.73 (ENT-D13 Gateway ceiling owned by Entitlements, no Billing change). No code change.
- **`config.go` dev key exception (BIL-OPS-7).** `sk_test_` Stripe keys now accepted locally alongside `rk_test_`; `rk_test_` remains required in CI and staging. README and `.claude/development-guide.md` updated.
- **AZ-2 closed.** B-O19 (`GET /api/v1/operator/billing/reports/trial-addons`) added to the OP-G4 Billing route table in `iam-authz-enrichment` unit and e2e tests. No AuthZ code change needed (the whole `/api/v1/operator/` prefix is admitted).
- **BL-OQ-31 (c) closed.** `billing.trial_addon_cap.changed` confirmed in Audit Log `taxonomy.go` and `taxonomy.json` since `v0.4.0`; current release `v0.7.0`. IAM team deploys `v0.7.0` per environment; SRE then sets `FEATURE_TRIAL_CAP_OVERRIDE=true` in Billing Helm values. No Billing code change.

### Fixed — Notification namespace is `notification`, not `tender-app` (LLD rev 0.87)

- Notification's first hand-off named `tender-app`; it runs in its own `notification` namespace (their HLD v0.8, C-COM-5). As built, B-I2 would have refused every Notification call. `NOTIFICATION_CALLER_PRINCIPAL` and `istio.notificationPrincipal` are now `cluster.local/ns/notification/sa/notification-router`, and `networkPolicy.notificationNamespace` is `notification`. The pod label, the Router-only admission and the route are unchanged. The earlier changelog entries that name `tender-app` were corrected in place.

### Changed (2026-12-05 — Notification confirmed the B-I2 pod label)

- Notification confirmed `app.kubernetes.io/name: notification-router` in `notification`, so `networkPolicy.notificationPodLabels` is unchanged and the "assumed" notes in the chart comment, README, LLD and `.claude/` are replaced by "confirmed". They will call B-I2 from the Router only, with no identity headers, cache 300 s, and email the owner only on `404 BILLING_CONTACT_NOT_FOUND`. They start in staging.

### Added (2026-12-05 — Notification hand-off C-COM-2: billing-contact read, B-I2)

- **B-I2 `GET /api/v1/internal/tenants/:id/billing-contact`** returns `{name, email}` to Notification, which reads the contact at routing time because events carry no personal data (HLD §9.4). Mesh-only: `requireNotificationCaller` admits the principal in `NOTIFICATION_CALLER_PRINCIPAL` (`cluster.local/ns/notification/sa/notification-router`); any other caller, including the BFF, gets `403`. `404 BILLING_CONTACT_NOT_FOUND` (new code) when the account has no contact email (never set, or nulled by `pii-minimisation`) or no account exists; Notification then emails the owner only. The address is never logged. Not behind a feature flag.
- **Helm:** the AuthorizationPolicy admits the principal on `GET /api/v1/internal/tenants/*/billing-contact` only (the CD-19 pattern); the NetworkPolicy admits Notification's pods (`networkPolicy.notificationNamespace` / `notificationPodLabels`). **The pod label `app.kubernetes.io/name: notification-router` is an assumption** (the hand-off names only the namespace and ServiceAccount); Notification must confirm it.
- Route count 47 → 48; OpenAPI regenerated.
- **Open (Notification questions):** the contact's locale is not stored (Notification uses the tenant's default); whether the contact also gets the day-30 suspension email, whether `TenantSubscriptionCancelled.reason` may be shown, and whether `invoice_ref` has a customer-facing URL are Commercial decisions not made here.

### Added (2026-12-04 — RFC 9457 Problem Details error catalog)

> **Breaking change for API consumers:** all error responses return `Content-Type: application/problem+json` with the RFC 9457 body shape (`type`, `title`, `status`, `detail`, `instance`, `code`, `traceId`, `tenantId`). Clients parsing a previous proprietary error format must migrate to this contract; the `code` values are preserved.

- **`docs/errors.md`**: complete error catalog listing all 72 error codes with HTTP status, type URI (`https://errors.bcbpsolutions.com/commercial/<code-in-kebab-case>`), and meaning. Companion to LLD §17 and the Go constants in `internal/domain/errors.go`.
- Error formatting, `application/problem+json` serialization, `traceId`/`tenantId`/`instance` enrichment, field-level validation errors, structured error logging and panic recovery are all owned by `platform-gincommon` v2.9.0 (`BIL-API-6`; `make guards` enforces no bypass). No service-level error DTOs or response mappers exist.

### Changed (2026-12-04 — LLD rev 0.86: platform library updates and code alignment)

- **Platform libraries to latest:** `platform-gincommon/v2` v2.8.0 → **v2.9.0** (adds `StartSpan`/`SpanRef`/`SpanRefFromContext`, `PushMetrics`, `problem.SwaggerDefinitions`; fixes stable `validationErrors` field-name order), `platform-pgcommon/v2` v2.1.0 → **v2.2.0** (adds `IsInsufficientPrivilege`, `IsRLSViolation`), `go.opentelemetry.io/otel` v1.47.0 → **v1.48.0** (OTel `sdk`, `trace`, `log`, `metric` updated together).
- **`internal/adapters/eventbus/glue_codec.go` deleted** — replaced by `events.GlueCodec` from platform-events v2.4.0 (closes the BIL-OPS-2 exception from rev 0.80 follow-up (a)). `glue_client.go` rewritten: `glueAdapter` implements `events.GlueClient`; `asciiEscape` moved to `schemas.go`. Tests updated to use `events.GlueClient`/`events.NewGlueCodec` directly.
- **`internal/adapters/observability/tracer.go` refactored** — no direct OpenTelemetry imports remain; spans via `gincommon.StartSpan`, links via `gincommon.WithSpanLink`, log correlation via `gincommon.SpanRefFromContext` (gincommon v2.9.0). Closes the tracing exception noted in ARCHITECTURE.md.
- **`internal/adapters/postgres/tx.go`** — `mapDBError` now maps `pgcommon.IsRLSViolation` and `pgcommon.IsInsufficientPrivilege` to `ErrInternal`; `isDBUnavailable` removed, replaced by `pgcommon.IsUnavailable`.
- **`internal/adapters/postgres/db.go`** — `MigrationDSN()` delegates to `pgcommon.MigrationDSNFromEnvStrict()`, returning `(string, error)`; callers in `cmd/migrate/main.go` and `cmd/server/main.go` updated. Never falls back to the app DSN (which may point to PgBouncer).
- No contract, schema, config-default or behaviour change; every gate passes (`make ci`).

### Added (2026-12-04 — LLD rev 0.85: subscription unit tests and local seed script)

- **`internal/adapters/http/subscription_test.go`** (718 lines): unit tests for the six subscription HTTP endpoints — B-P1 `GET /subscription`, B-P4 `POST /subscription/checkout`, B-P12 `POST /subscription/cancel`, B-P13 `POST /subscription/resume`, B-P14 `POST /subscription/reactivate`, B-P22 `GET /subscription/history`. Uses a `subscriptionStub` service double against the production router; perspectives: happy paths, auth guards, input validation, service errors, infrastructure failures and boundary values.
- **`scripts/seed-master.sh`**: idempotent local seed for manual testing of subscription endpoints against the full local stack (`make docker-up && make migrate && make run`). Uses fixed, memorable UUIDs with `ON CONFLICT DO NOTHING`. Read-only tenants created via B-O1 (operator stub); mutation tenants (cancel, resume, reactivate) written directly via the system pool to bypass the provider restriction. Safe to re-run.
- **README fixes found in this review:** scripts listing updated; two stale `PostgreSQL 17` references in the Repository layout and dependency table corrected to `PostgreSQL 19`.

### Changed (2026-12-04 — LLD rev 0.84: repository state)

- Documentation said the code sat on stacked `feat/billing-phase-*` branches and `main` held only the LLD. All phases are merged to `main` and the branches are deleted: README, ARCHITECTURE, CONTRIBUTING (base branch is `main`), `.claude/CLAUDE.md`, VERSIONING (release blocker 1 removed and the rest renumbered), the LLD status and deployment-stage lines, and open item W-8 are corrected.

### Changed (2026-12-03 — LLD rev 0.83: latest Go, Postgres and local images)

- Go 1.26.11 → **1.27.4** (`go.mod`, the Dockerfile builder re-pinned by digest, `make pin-base-images`); every module and tool at its latest release.
- **Postgres 19** (`postgres:19-alpine`, was 17) in `docker-compose.yml` and every testcontainers suite. The PostgreSQL 18+ images keep the cluster in `/var/lib/postgresql/<major>/docker`, so the compose volume is now mounted at `/var/lib/postgresql`; an existing Postgres 17 volume must be recreated once (`make docker-reset`).
- floci 2.1.0 → 2.6.0, Valkey 7 → 9, WireMock 3.5.4 → 3.13.2. pgbouncer pinned to `v1.26.1-p0` (as Entitlements and Usage & Metering); `stripe-mock` and the `:main` IAM/Entitlements images track the latest tag.
- All 33 test packages pass on Postgres 19. Production's Postgres and Go versions are Platform-SRE's decision (open item VER-1).

### Fixed (2026-12-03 — LLD rev 0.82: security review)

- **`client_secret` (BIL-API-4):** the 3-D Secure secret was stored in `client_action` and in the idempotency record, and returned by B-P8, B-P9, B-P21 and B-P22 to any `billing.view` holder. It is now returned in the synchronous `202` of B-P4, B-P7 and B-P20 only; rows keep `{"type":"3ds"}`, the read views drop it (also from rows an older build wrote), and the idempotency record redacts it. A lost secret is resumed through B-P23. No schema change.
- **Documentation pages:** `/asyncapi` and `/docs/swagger/*` send `Referrer-Policy: no-referrer` and `base-uri`/`form-action`/`frame-ancestors 'none'`; `/asyncapi` drops Google Fonts and escapes every spec name written into an attribute (copy cells use `data-copy`, not inline JS); the Swagger page pins swagger-ui-dist 5.36.0 with SRI and a path-scoped CSP.
- **Architecture:** the http adapter no longer imports `api` (`make arch-lint` was failing); the router passes the AsyncAPI bytes to the page handler.
- **Decided against:** the customer idempotency key `bsub:<id>:customer` stays (a tenant-derived key would lock out a corrected retry for 24 h; see LLD rev 0.82).

### Changed (2026-12-03 — LLD rev 0.81: local stack and documentation pages)

- **Fixed:** `GET /asyncapi` returned 500 because the page parser rejected union schema types (`type: [integer, 'null']`); it now renders them as `integer | null`. `/asyncapi` is the HTML page, `/asyncapi.yaml` the raw document; the e2e test checks both.
- **Added:** `make docker-up-min` (Postgres, PgBouncer, floci, stripe-mock only) and `make docker-clean` (stopped containers, unused images, build cache).
- **Fixed:** `make run` no longer `kill -9`s whatever listens on `:8080` before `.env` is read (that was Docker Desktop's port proxy, which took the daemon down).
- **Changed:** org-membership's host port is `8083` (was `8080`, which clashed with other local services); `.env-example` `CORE_BASE_URL` follows. `.env` needs `CORE_BASE_URL=http://localhost:8083` and the `AUDIT_*` lines.
- **Docs:** README, ARCHITECTURE, `.claude/*` and the LLD (§7.6, revision 0.81) aligned; local dependency table, stale-database and `init-db.sql` troubleshooting added; multi-arch image request LD-1 recorded in `docs/lld/billing-open-items.md`.

### Changed (2026-12-02 — LLD rev 0.80: dependencies upgraded)

- Shared platform libraries to their latest releases: `platform-gincommon/v2` v2.8.0, `platform-pgcommon/v2` v2.1.0, `platform-events/v2` v2.4.0 (all additive). `platform-audit` v0.1.2, `gin` v1.12.0, OpenTelemetry v1.47.0, `stripe-go/v87` v87.2.0 and Go 1.26.11 were already the latest.
- Every other module upgraded (`go get -u ./...`, `go get -u tool`), including the AWS SDK v2, `validator` and golangci-lint v2.15.0. No code, contract, schema, config or behaviour change.

### Changed (2026-12-01 — LLD rev 0.79: `UsagePeriodClosed` verified, BL-OQ-24 closed)

- Usage & Metering's `UsagePeriodClosed` (their LLD rev 0.5, `d290a0a`) is checked by a new contract test: their schema is vendored in `test/contract/testdata/producers`, and a normal month, both parts of a conversion month, a correction and `limits: {}` pass both schemas and Billing's decoder.
- "One per tenant per UTC month" corrected in the AsyncAPI and LLD: a conversion month closes two periods, and a correction re-sends a period with `revision` + 1.
- New nullable column `usage_period_records.revision` and optional AsyncAPI field `revision`; the upsert keeps the higher revision, then the newer envelope time. `limits` may be `{}` and is stored as sent.
- `USAGE_BILLING_CONSUMER_ENABLED` stays `false` until Usage & Metering registers the schema in Glue and Audit Log filters it out of `usage-audit-q` in the environment.

### Changed (2026-11-29 — LLD rev 0.78: override history in Billing)

- Audit Log declined AL-3 (D-31), so the trial add-on report's override columns now come from Billing. New append-only tenant table `trial_addon_cap_history` (RLS; `billing_app` `SELECT, INSERT`): B-O18 appends a row in the same transaction as its AL-5 entry; a conversion that removes an override appends one (`source = conversion`, back to the default, no audit entry: PF-3).
- The report gains `override_changes`, `override_cap_added_minor` and `overrides_removed_at_conversion`; the totals add `override_tenants`.
- Entitlements' reply (PRs #10 `cd1dd22`, #11 `abbe61b`, LLD 1.27; not released): T-1 done (an add-on event for a purged tenant is acked, and a purchase's pack forfeited, on Core's `TENANT_NOT_FOUND` only), T-2 docs. No contract change; the vendored Entitlements pin is `abbe61b`, and trial purchases need Entitlements `abbe61b` or later. No Billing code change.
- Audit Log released `v0.4.0` (tag on `0678f22`); its `api/taxonomy.json` is identical to the vendored copy, so the recorded pin is now `v0.4.0`. Not deployed anywhere, so `FEATURE_TRIAL_CAP_OVERRIDE` stays `false`.

### Added (2026-11-29 — LLD rev 0.77: Billing's own open items B-1 to B-3)

- **B-1, BL-OQ-32: monthly trial add-on report.** New CronJob `trial-addon-report` (`0 6 * * *`) stores the previous calendar month (UTC) once in the new table `trial_addon_reports` (billing_system only), with one `commercial.cross_tenant_job.ran` entry. New operator route **B-O19** `GET /api/v1/operator/billing/reports/trial-addons?month=YYYY-MM` returns it as `text/csv`; new error `404 REPORT_NOT_FOUND`. Per tenant and currency: confirmed trial purchases (count, packs, tokens, amount), purchases not completed, refunds, disputes opened, chargebacks lost, conversion and lifecycle; then a total row per currency. `billing_system` gains `SELECT` on `refunds` and `invoice_links`. The override metrics wait for Audit Log's cross-tenant read (AL-3). Helm: CronJob schedule, B-O19 in the operator `HTTPRoute`, `trial-addon-report` in the daily `BillingCronJobNotSucceeding` rule.
- **B-3: certification suite `cert-1.1`.** Adds the required case `one_off_charges/currency_independence` (a one-off USD invoice, then an AED subscription on the same customer); 31 required cases. `PROVIDER_CERT_SUITE_VERSION` defaults to `cert-1.1`; the `manual` exempt record is written for `cert-1.1`. `cert-1.0` stays defined.

### Changed (2026-11-29 — LLD rev 0.77)

- **B-2:** the vendored Audit Log taxonomy is at `61e112c` (PR #29, `billing.trial_addon_cap.changed`), and the contract test's `awaitingAuditTaxonomy` exception is removed. `FEATURE_TRIAL_CAP_OVERRIDE` still waits for Audit Log `v0.4.0` to be deployed.
- 47 endpoint ids (B-O1 to B-O19), eleven CronJobs, everywhere they are listed.

### Changed (2026-11-29 — LLD rev 0.76: Entitlements' reply on trial token add-ons)

- An expired trial sees `ineligible_reason: not_active` (Entitlements' reason); `trial_inactive` only before Entitlements PRs #8 and #9 are deployed. Packs of an unconverted trial are forfeited at IAM's purge (Entitlements E-9). No purchase is granted after offboarding (BL-OQ-31, EN-3a).
- Docs aligned with the code and the partner teams (three reviews of 29 Nov 2026):
  - LLD rebased on HLD v0.69; sibling versions AuthZ 1.54 (`b1f980b`), Audit Log 0.39 (`61e112c`, release `v0.4.0` to come), Entitlements 1.25 (`d4def73`);
  - B-O1 to B-O18 everywhere (OP-G4, operator `HTTPRoute`, README, ARCHITECTURE); B-O18 "raise or lower", gated on Audit Log `v0.4.0` being deployed in the environment;
  - reason order for a trial tenant (`not_available`, Entitlements' reason, `unlimited_quota`, `owner_only`), §17 error rows, 88 config keys, provider key `bsub:trial:<tenant_id>:customer`, AL-5 type `billing.trial_addon_cap.changed` in §10.6;
  - trial-cost review: a monthly report with a quarterly review (P-4A, BL-OQ-32);
  - BL-OQ-31 per-team status, T-1 for Entitlements, §20.10 gates; `billing-open-items.md` BL-OQ-31 and BL-OQ-32 rows;
  - 77 invariants, `trial_addon_caps` in the ER diagram, `FEATURE_TRIAL_CAP_OVERRIDE` in the flag lists; `BIL-IDEM-2` marked done in `docs/invariants-coverage.md` (76 done, 1 partial).
- **Migrations consolidated** (owner decision 29 Nov 2026; the service has never been deployed): Billing's twelve migrations `000001_initial_schema` … `000012_trial_token_addons` are replaced by one `000001_initial_schema` (`.up.sql` / `.down.sql`) that produces the same schema. Later `ALTER`s are folded into the `CREATE` statements (`saga_state` declares `reverting`; `idx_saga_due` and the 100000 `requested_seats` bound in their final form); the view, seed price book, provider certifications, audit-outbox RLS, helper grants and `trial_addon_caps` are in the same file. Proven by applying the old chain and the new file to two fresh Postgres 17 databases: `pg_dump --schema-only`, the seeded rows and a catalog query (enum order, columns, constraints, ACLs, RLS flags, function grants) are identical; the down migrations leave identical databases too. `billing_schema_migrations` now ends at version `1` (`test/postgres/schema_test.go`, `cmd/migrate` test); docs (LLD §4.4, §19.1, README, ARCHITECTURE, CONTRIBUTING, `.claude`) updated.

### Fixed (2026-11-29 — LLD rev 0.76: review fixes for trial token add-ons)

- **B-1 (money):** an offboarded trial account has no subscription, so the offboarding close never ran for its open add-on purchases. The lifecycle follow-up now adds `close_addons` for an offboarded account with no live subscription and an open purchase (`FollowUpRepository.Due`), run by `closeOpenAddons`. `confirmAddon` never grants to an offboarded account: it cancels the purchase and parks the payment `paid_after_cancel` (SEV-2 `BillingPaymentParked`), and `AddonInvoicePaid` answers `applied:paid_after_cancel`. Test: `TestOffboardedTrialAddonNeverGranted`.
- **B-2:** `TenantSuspended` is no longer applied to a trial account with no live subscription (skip reason `trial_suspension`). Realm Provisioner reactivates a trial with `TrialReactivated`, which Billing does not consume, so the account would have stayed suspended for good; Entitlements refuses a suspended trial anyway. Test: `TestTrialAccountSuspensionNotApplied`.
- **H-1:** a `TenantQuotaAddOnChanged` refund's `billing_ref` must be a canonical UUID, since Entitlements decodes it as `uuid.UUID`; the contract-test mirror is updated and the vendored Entitlements commit is `d4def73`.
- Tests: an expired trial gets `not_active`; Entitlements' live eligibility shape (`{"eligible": true, "reason": null}`).

### Added (2026-11-28 — trial token add-ons, LLD rev 0.75)

- **LLD rev 0.75** designs the HLD v0.69 decision that trial tenants may buy token add-ons:
  - `BIL-ADD-1` is rewritten; new `BIL-ADD-5` trial cap (1 pack / USD 50, raisable by `platform_operator` up to 10 packs / USD 2,000);
  - new operator route B-O18 `PUT …/trial-addon-cap`, behind `FEATURE_TRIAL_CAP_OVERRIDE=false`;
  - migration `000012_trial_token_addons`;
  - B-P19 / B-P20 trial rules: owner only, USD, active trial only;
  - packs survive conversion;
  - cross-team items in BL-OQ-31.

  Built on the same branch:
  - migration `000012`;
  - trial eligibility and the cap under the tenant lock;
  - USD account and customer on the first trial purchase;
  - B-O18 with its AL-5 entry (route registered only with the flag on);
  - override deleted on `TenantConverted`;
  - Helm operator route;
  - tests: `TestBIL_ADD_5_*`, `TestTrialAddon*`, `TestTrialTokenAddonFlow`, `TestE2E_TrialAddonCapAndPurchase`.

  Trial purchases fail closed (`trial_inactive`) until Entitlements serves trial eligibility (BL-OQ-31). Not built: the certification currency case (needs a suite version bump).

### Changed (2026-11-28 — LLD rev 0.74: rebase on Commercial HLD v0.68)

- **LLD rebased on HLD v0.68**, which records the alignment review's decisions (HLD §17.11): no operator plan, seat or add-on changes, Billing's 5xx release gate, PD-LLM-1 and ENT-D6 approved, the `manual` adapter exempt, the gateway namespace to confirm with Platform-edge. Each was already the LLD's position; docs only.

### Fixed (2026-11-28 — alignment review step 5: remaining decisions, LLD rev 0.73)

- **Money: refunds in flight count against what is left to refund** (D-L14). B-O3, B-O8 and B-O9 subtract pending refunds, so two refunds cannot together pay back more than was paid. B-O9 `refund` now uses one key per subscription (`refund:signup:<id>`): a retry without a client `Idempotency-Key` used to start a second refund of the whole payment.
- **Webhooks in provider order** (D-L11, `BIL-PAY-5`): a claimed batch is processed in `provider_created_at` order (`UPDATE … RETURNING` has none).
- **Security (`BIL-AUTH-4`):** B-I1 refuses `commercial-system` (by `x-user-id` or role) even behind the Signup BFF's mesh principal; the route reads no CD-19 identity, so the shared check never saw it.
- **Invariant tests** (D-L15): every one of the 76 `BIL-*` invariants has a test named after its ID (28 renamed, 1 split, 11 new); `docs/invariants-coverage.md` updated (74 done, 2 partial).
- **Collection pause** (D-L2): B-P5, B-P10 and B-P11 answer `409 COLLECTION_PAUSED`.
- **Idempotency** (D-L3): a retryable `409` (`REQUEST_IN_PROGRESS`, `CONCURRENT_UPDATE`, `OPTIMISTIC_LOCK_CONFLICT`) is no longer stored and replayed for 72 h.
- **Reasons kept** (D-L5, C-5): B-P12's cancellation reason and comment on the history row; B-O5's reason on the run and in its audit entry (migration `000011_request_reasons`).
- **Smaller fixes:** refund events settled in the operator's request carry the operator (C-1); job events carry `user_agent: commercial-billing/job:<name>` (C-2); the renewal top-up row uses the account's currency (C-3); B-O11 answers snake_case (C-4); `view_invoices` needs `billing.download_invoice` (C-7); `internal/domain` imports only the standard library (C-8); a depguard rule keeps `net/http` and Stripe out of `adapters/postgres` (C-9); the unused `InitialSagaState` is removed (D-L12).
- **First deploy:** `check-first-deploy.sh` step 4 requires `STRIPE_FINAL_RETRY_ACTION=cancel`, confirming the Dashboard-only final-retry setting (`DUNNING_FINAL_ACTION`, D-L19).
- **LLD rev 0.73:** the remaining decisions D-L4, D-L6 to D-L8, D-L13, D-L16 to D-L18 and D-L20, and the stale text L-7 to L-18; §20.10 items 9 (gateway namespace, to confirm with Platform-edge) and 14 (operator issuer and JWKS per environment).

### Changed (2026-11-28 — alignment review step 4: rebase on Commercial HLD v0.67, LLD rev 0.72)

- **LLD rebased on HLD v0.67**, which brings the decisions this LLD had closed into the HLD (HLD §17.10). The settle-only sign-in for a suspended owner is **CD-59** (HLD v0.66 numbered it CD-57, already used for the Model Gateway choices). Docs only; no code change.

### Fixed (2026-11-28 — alignment review step 3: functional fixes F-1 to F-13, LLD rev 0.71)

- **Money: B-P4 no longer re-applies an upgrade a callback already applied** (F-5, `BIL-CONC-2`). After `ChangePrice`, the request is re-read under the lock; before, a racing `invoice.paid` led to two `TenantPlanChanged` or put the applied change back to `pending_payment`. Test `TestUpgradeSettledByCallbackDuringProviderCall`.
- **Money: offboarding voids and cancels open token add-on purchases** (F-9, §8.8.4); a paid one is parked `paid_after_cancel`, never granted. Test `TestOffboardingCancelsOpenAddonPurchase`.
- **Money: a closed purchase is never reopened by its own request** (`BIL-CONC-2`). If offboarding, a renewal top-up or `purchase-expiry` closed a seat or add-on purchase while B-P7 / B-P20 waited on the provider, the request reopened it and, when paid, granted it; now the payment is parked `paid_after_cancel` (SEV-2).
- **Money: prices at renewal** (F-12, `BIL-SUB-8`). A downgrade's provider schedule and B-P3's renewal estimate use the target plan's row effective at the renewal; a seat reduction re-applied after a blocked downgrade uses the current plan's row at the renewal.
- **Reactivation on another interval** (F-4, §8.9) updates the subscription's `interval` and the seat item's price row once the checkout completes; **above 1000 seats** (F-13) it no longer fails: migration `000010` raises `checkout_sessions.requested_seats` to 100000.
- **Conversion reversal:** the completion page fires once at the 8th failed completion however many RP-4 retries came first (F-6); a webhook deferred by a reversal retries every minute without spending an attempt, so it is never parked (F-7, new `LedgerRepo.Defer`).
- **Errors** (F-3): a missing provider object is `500 INTERNAL` (paged), not `422 PROVIDER_PRICE_MISMATCH`; B-P18 without a PDF is `404 INVOICE_NOT_FOUND`.
- **Reconciliation** (F-10, §8.13) now reports `seats_mismatch`, `plan_mismatch` and `invoice_mismatch`.
- **Read views** (F-11): B-P1, B-O7 and B-O10 show `pending_plan_change`, `scheduled_reduction` and `open_purchases` (without `client_action`, `BIL-API-4`); `invoice_links` is written when an invoice is mirrored.
- **Configuration:** new accounts use `DEFAULT_PAYMENT_PROVIDER` (F-1); `.env-example` has the `AUDIT_*` keys platform-audit requires (F-2).

### Changed (2026-11-28 — alignment review step 2: rebase on Commercial HLD v0.66, LLD rev 0.70)

- **Outbox retry budget** (HLD §9.3 v0.66, BL-OQ-29 closed). `OUTBOX_MAX_ATTEMPTS` defaults to 10 (was 5; range now 1–20), and the new `OUTBOX_RETRY_BACKOFF` (`30s`, 1 s–5 min) and `OUTBOX_MAX_RETRY_BACKOFF` (`5m`, 30 s–30 min) are passed to `outbox.Runner`; before, platform-events used a 1 s backoff and an SNS or Glue outage dead-lettered every row within about a minute. Now a row dead-letters after about 32 min. Code (`internal/config`, `cmd/server/events.go`) and Helm values.
- **LLD rebased on HLD v0.66.** BL-OQ-30 closed: B-P14 is the only read-only exemption and B-P26 stays denied; a `billing_lapse`-suspended owner settles through the CD-57 settle-only sign-in (IAM builds it; support until then). `FEATURE_TOKEN_ADDONS=true` also waits for Audit Log `v0.3.0` in the environment. §18.10 RP-4 row and the §7.3.1 D-1 note corrected. Open items §3.1 (HLD merge) done.

### Fixed (2026-11-28 — alignment review step 1: money and security, LLD rev 0.69)

From the HLD/LLD/code alignment review (`billing-hld-lld-code-alignment-report.md`, Commercial folder).

- **Money: a failed renewal top-up now enters dunning** (§8.6.3, §8.8.1). `PaymentFailed` ignored the top-up's `subscription_update` invoice, so the subscription never went `past_due` and no `TenantPaymentPastDue` was sent. Test `TestPaymentFailedRenewalTopUpEntersDunning`.
- **Money: a cancelled seat purchase's invoice is voided** (§8.5.1). At renewal (superseded by the top-up) and at offboarding, the open proration invoice is voided before the purchase is cancelled (`closeSeatPurchaseInvoice`); a failed void retries; a paid one is parked `paid_after_cancel` (SEV-2). Before, the customer could still pay for seats never granted.
- **Security: log redaction implemented** (§10.1). `app.RedactingLogger` wraps the root logger of `cmd/server` and `cmd/jobs`: secrets and signatures, `client_secret`, payment-method ids (last 4 kept), e-mail addresses (salted SHA-256, `LOG_HASH_SALT`), `export_s3_key`, `reactivation_reason`. Golden test `TestRedactingLoggerGoldenLines`.
- **Compliance: RP-4 review trigger** (§10.6, HLD §11.6). B-O8 logs `alert=BillingOperatorReviewNeeded` once per recorded reversal request.
- **Security: reconciliation tenant from Billing's customer mapping** (`BIL-PAY-3`, §8.13), not the invoice metadata; the Stripe listing now carries the invoice's customer; a failed lookup is recorded unrepaired.
- **Money: B-O8 skips the refund while a chargeback holds the funds** (§8.2, D-L10): `needs_response`, `under_review`, `lost`; inquiries (`warning_*`) and won disputes still refund.
- **B-O9 `close_refunded`** (§5, §9.3.1, D-L9): closes a confirmed direct signup IAM could not complete, after its B-O3 refund (cancel at the provider, subscription ended, saga `refunded`); before, nothing could end it and it kept billing. `resolved_manually` now only from `awaiting_tenant_converted` (F-8). OpenAPI regenerated.
- **Docs:** LLD rev 0.69; runbooks `operator-review.md`, `reversal-decision.md`, `stuck-conversion-saga.md`; invariants coverage (`BIL-PAY-3`).

### Fixed (2026-11-28 — Billing ↔ Signup BFF compatibility, LLD rev 0.68)

- Checked against `bff-signup` `main` at `c2e9a1d`. B-I1 route, mesh principal, NetworkPolicy, `Idempotency-Key`, body and every status are compatible.
- **Money: a paid 3-D Secure signup was cancelled after the window.** B-I1 and `purchase-expiry` cancelled an expired pending signup without checking the payment, so a customer who completed 3-D Secure just before `SCA_ABANDON_AFTER` was charged, answered `410`, and the paid invoice was ignored. Both now re-read the provider subscription first and activate a paid one exactly as the paid path does (`201`, saga); only an unpaid one is cancelled (`activateSignup`, `expireCharge`). A first invoice paid after Billing ended the signup anyway is parked `failed:paid_after_end` (SEV-2 `BillingPaymentParked`) instead of ignored. Test `TestDirectSignupPaidJustBeforeExpiry`.
- **Docs:** LLD §5.4.2 response table (`409` id caveat, `404` flag off, `415`, `503 PROVIDER_NOT_ENABLED` / `REQUEST_TIMEOUT`, `403` vs plaintext refusal), step 4, timing, §8.3 failure table, SRE-3 migration name; open items §4.7 (SB-1 to SB-4); runbook `operator-review.md`.
- **Hand-off to the Signup BFF:** `billing-handoff-to-signup-bff-compatibility.md`.
- **BFF's reply** (`signup-bff-reply-to-billing-compatibility.md`): SB-1, SB-3, SB-4 done and merged in BFF PR #7 (`91ade7b`); Billing reviewed it (587 BFF tests pass, B-I1 unchanged on the wire). SB-2 (Pact) waits on Billing's broker details.

### Fixed (2026-11-28 — Billing ↔ AuthZ Enrichment compatibility, LLD rev 0.67)

- Checked against `iam-authz-enrichment` `main` at `417fad8` (release `v0.2.0`). Headers, the operator path (all platform-realm roles forwarded, nil-UUID tenant, B-O1 to B-O17), `billing-authz-q` and the B-W1 bypass are compatible.
- **Break found, new BL-OQ-30:** AuthZ's read-only gate denies every mutation of a `cancelled` tenant, so B-P14 (reactivate) never reaches Billing; a `suspended` tenant cannot sign in. LLD §8.8.3 and §8.9 now say so; AuthZ is asked to exempt B-P14, and the suspended path needs an HLD decision.
- **Operator gateway:** the operator `jwt_authn` provider is named `platform` (was `platform-edge`), matching the Platform-edge spec and AuthZ's `JWT_OPERATOR_PAYLOAD_KEY`.
- **Test:** every operator route accepts AuthZ's real headers (nil-UUID `x-tenant-id`, Keycloak role list).
- **Docs:** operator header contract (§5.2), B-O17 role (§5.3), §13.1 provider name, AuthZ LLD v1.52; open items AZ-1 to AZ-3.
- **Hand-off to AuthZ Enrichment:** `billing-handoff-to-authz-enrichment-compatibility.md`.
- **AuthZ's reply** (`authz-enrichment-reply-to-billing-compatibility.md`): AZ-1 (AE-52: only B-P14 exempt from the read-only gate), AZ-2 (`JWT_OPERATOR_PAYLOAD_KEY=platform`) and AZ-3 merged in AuthZ PR #48 (`1477b0f`), release pending. Billing reviewed it (AuthZ's tests pass). B-P14 stays owner-only in Billing (`subscription.change_plan`). B-P26 and the HLD reading wait for the Commercial HLD owner; BL-OQ-30 (b) is still open.

### Fixed (2026-11-28 — Billing ↔ Org & Membership compatibility, LLD rev 0.66)

- Checked against `iam-org-membership` `main` at `b7a2410`. I-11, I-18 and `billing-orgm-q` are compatible; Core's consumed schemas are byte-identical (now recorded at `b7a2410`).
- **No Core-bound event while a conversion is being undone** (§8.2 step 4): while the saga is `reverting` (B-O8) or `refund_pending` (B-O9), `TenantPlanChanged`, `TenantSeatsChanged`, `TenantPaymentPastDue`, `TenantSubscriptionCancelled` and `TenantReactivated` are deferred (`REQUEST_IN_PROGRESS`, retried) instead of sent. Before, the `customer.subscription.deleted` caused by B-O8's own provider cancel emitted `TenantSubscriptionCancelled`, which Core dead-letters after RP's revert or which makes Core skip the revert reset (BL-OQ-27 a). Regression test `TestNoCoreEventWhileConversionUnwinds`.
- **Docs:** LLD §18.2 (Core LLD 2.66, `over_cap` retired), §7.3.1, §10.2 (Core's CD-19 tests), §18.10 (I-18 cold-cache budget); SRE-3 now names `000000_initial_schema`.
- **Hand-off to Core:** `billing-handoff-to-org-membership-compatibility.md` (C-1 `om:seat_usage` cache vs LLD, C-2 AsyncAPI `TenantSuspended` producer, C-3 optional no-op).
- **Core's reply** (`org-membership-reply-to-billing-compatibility.md`): C-1 to C-3 done and merged in Core PR #76 (`234bd54`); C-3 narrowed to a reverted conversion. Billing re-checked the PR (no schema, route or Helm change; Core's suites pass).

### Fixed (2026-11-27 — Billing ↔ Audit Log compatibility, LLD rev 0.65)

- Checked against `iam-audit-log` `main` at `e995889`. **No wire break**: all 12 AL-5 entry types are direct-write types in Audit Log's taxonomy; the six `billing.events` types are classified; identity, network and Glue decoding match.
- **Events:** automated changes now always carry envelope `actor = …00c1`; the literal `commercial-system` is no longer sent (`port.SystemActor`, LLD §7.3.1).
- **AL-5:** an entry whose actor is `…00c1` is written as `{service_account, …00c1}`, not as a user (e.g. a B-O8 reversal completed without an operator). `billing.adjustment.issued` targets `{adjustment, <adjustment_id>}` instead of `{subscription, <tenant_id>}`.
- **Contract test:** Audit Log's `api/taxonomy.json` is vendored and `TestAuditEntryTypesAreDirectWriteInAuditLogTaxonomy` checks every `EntryType` literal in `internal/` against it.
- **Docs:** LLD §7.3.1, §10.6, §18.3 list every bus and AL-5 type, target type and automated actor; open-items metadata specs match the code.
- **Hand-off to Audit Log:** `billing-handoff-to-audit-log-compatibility.md` (AU-1 automated Billing events recorded as `iam_system`; AU-2 release and deploy `≥ e995889` before token add-ons; AU-3, AU-4 hygiene and docs).
- **Audit Log's reply** (`audit-log-reply-to-billing-compatibility.md`, 2026-11-28): AU-1, AU-3, AU-4 done (#27); released as `v0.3.0` (`495b742`), not deployed. Billing re-checked at the tag (contract test passes, vendored files recorded at `495b742`); `FEATURE_TOKEN_ADDONS` stays `false` until `v0.3.0` is deployed.

### Changed (2026-11-27 — Realm Provisioner re-check after RP #65 and #66, LLD rev 0.64)

- Re-checked against `iam-realm-provisioner` `main` at `d3f4e3c`. **Compatible; no Billing code change.** R-1 to R-6 are merged (RP #65): RP-4 detached and Billing-only, queue `billing-realm-q`, namespace `iam`, RP-3 plan enum, docs.
- RP-4's idempotency record is now written in the revert's transaction, so a revert that landed always replays `200` (kept 30 days). The open item on a revert whose RP ledger write failed is closed.
- RP #66 aligned the shared platform libraries with Billing's (gincommon v2.7.0, events v2.3.0, pgcommon v2.0.2, audit v0.1.2). Schemas unchanged; the vendored RP schema is recorded at `d3f4e3c`.

### Fixed (2026-11-27 — Billing ↔ Realm Provisioner compatibility, LLD rev 0.63)

- Checked against `iam-realm-provisioner` `fac6ea0`. **No wire break** on RP-3, RP-4, RP-11, `billing-realm-q` or the four `tenant-billing-q` events; the vendored RP consumed schema is byte-identical (now recorded as `fac6ea0`).
- **B-O8:** RP-4 `409 optimistic_lock_conflict` now answers `503 IAM_UNAVAILABLE` (retry with the same key) instead of `500 INTERNAL`; RP fails its key on that conflict, so a retry re-runs.
- **RP-11:** bounded by its 2 s budget (LLD §18.10) instead of the 30 s `RP_TIMEOUT_MS` sized for RP-3 and RP-4.
- **RP-3 body:** the unused `payment_method_id` field is removed from `port.ConvertRequest` (never set; RP ignores it).
- **Tests:** the adapter now runs RP's real UPPER_SNAKE problem bodies through `ClassifyRP3` and RP-4; the RP-4 success fixture is `200`, as RP answers; B-O8's scenario covers `optimistic_lock_conflict`.
- **LLD text aligned with the code:** `x-user-id: commercial-system` on IAM calls (§8.1.2, §10.2); RP-3 body `{plan, billing_subscription_id}` (§8.1.2, §18.1).
- **Hand-off to Realm Provisioner:** `billing-handoff-to-realm-provisioner-compatibility.md` in the Commercial folder (R-1 RP-4 not detached; R-2 queue names; R-3 namespace; R-4 RP-4 callers; R-5, R-6 hygiene and docs), tracked in `billing-open-items.md` §4.2.
- **Realm Provisioner's reply** (`realm-provisioner-reply-to-billing-compatibility.md`): R-1 to R-6 done on RP branch `fix/billing-rp-compat`, not merged (RP-4 detached, RP-D30; RP-4 for Billing only, RP-D31; queue names; namespace `iam`; plan enum; docs). Billing checked the diff and RP's tests (1661 pass).
- **B-O8:** a terminal RP-4 answer (`400`, `403` including an Istio denial without a problem body, `404`) now says which status and code and tells the operator to check the realm in B-O7 before repeating. Tests cover those answers and the plain-text `403`.
- **Reversal runbook and LLD §18.10:** RP-4 may answer `503` for up to 10 minutes while RP reverts in the background; the operator repeats B-O8 with the same key until `200`. `RP_TIMEOUT_MS` stays 30 s (B-O8 is bounded by `REQUEST_TIMEOUT`; a timeout and RP's `409` are retried alike).
- **B-O8 completes after a `503`** (LLD §8.2 step 4, §9.3.1; migrations `000008`, `000009`): B-O8 records the request on the saga first (new state `reverting`: reason, refund flag, dispute, operator), then calls RP-4. When RP-4 answers `503`, `409 operation_in_progress` / `optimistic_lock_conflict` or times out, the saga worker keeps calling RP-4 with the same key and completes the reversal (provider cancel, one refund under `refund:reversal:<billing_subscription_id>`, subscription ended, account back on trial, AL-5 with the requesting operator), even past the 7-day window. A terminal RP-4 answer drops the request (worker: SEV-2 `BillingReversalDecisionNeeded`). A different request while one is recorded answers `409 REQUEST_IN_PROGRESS`. B-O8 now requires a `confirmed` saga. RP-4's `200` is recorded (`reversal_rp_done_at`), so RP-4 is not called again and the request is never dropped; failed completions back off and page SEV-2 at the 8th attempt; a refund the provider never issued pages for a manual B-O3 refund instead of blocking; a repeat inside the lease answers `503`; B-O9 `refund` / `resolved_manually` and a late `TenantConverted` leave a `reverting` saga alone; `refund()` re-reads its row before its final commit; `reverting` is a `saga_state` of `commercial_billing_sagas_in_flight` (findings of an invariant review).

### Changed (2026-11-27 — Billing ↔ Entitlements compatibility re-check, LLD rev 0.62)

- Re-checked against `commercial-entitlements-service` `108939f`. **No wire change on Billing's side**: the contract test passes against Entitlements' live consumed schema, which is byte-identical to the vendored copy (now recorded as `108939f`).
- LLD §18.4 now lists `addon_eligibility.llm_tokens`, which Billing reads alongside `llm_token_quota_monthly`.
- BL-OQ-28 updated in `billing-open-items.md`:
  - **Still open on Entitlements:** F-1/F-2 (eligibility route and auth), F-5 (no Glue consumer codec, critical) and F-6 (now also covers `TenantSubscriptionCancelled` and `TenantReactivated`).
  - **New:** B-4 to B-8.
  - **Done:** the consumer event names, and BL-OQ-27 (b) E-1 to E-3.
- **Hand-off to Entitlements:** `billing-handoff-to-entitlements-compatibility.md` in the Commercial folder.
- **Entitlements' fixes re-checked** at `13ab5c7`, merged to Entitlements' `main` as `52d7ac6` (PR #4; reply `entitlements-reply-to-billing-compatibility.md`). Billing verified the diff and ran Entitlements' unit and pipeline suites (1028 pass):
  - F-1, F-2, F-5, F-6 and B-4 to B-8 are fixed in code. E-4 is decided: the add-on balance survives a conversion reversal (ENT-D14).
  - LLD §10.2 corrected: Entitlements' Istio rule for Billing is `GET` on the prefix `/api/v1/internal/tenants/*` (Istio has no mid-path `*`), and `billingReadOnly` narrows it to ENT-I1.
  - Open-items tracker updated. The Billing follow-up "Glue-framed delivery in `contract-live`" is closed by Entitlements' pipeline test.
- **F-3 / F-4 re-checked** (hand-off `billing-handoff-to-entitlements-f3-f4.md`, reply `entitlements-reply-to-billing-f3-f4.md`): Entitlements makes refunds idempotent on `billing_ref` through a `quota_addon_refunds` ledger (PR #5, merged to Entitlements' `main` as `e18c0e6`; Billing ran their unit and Postgres suites on `main`: 1048 and 102 pass). The Commercial TL decided F-4 (ENT-D15): `TenantEntitlementsChanged{cause: addon_change}` is allowed, drawdowns included. Entitlements also decided ENT-D16 (a fully refunded pack becomes `refunded`; `total_tokens` stays the purchased quantity). No Billing change.
- **Contract test:** Entitlements' three new consumed schemas (`inbound_billing_tenant_{plan_changed,subscription_cancelled,reactivated}.json`) are vendored and checked for every produced `TenantPlanChanged`, `TenantSubscriptionCancelled` and `TenantReactivated`. `contract-live` fetches all four Entitlements schemas from its `main`.

### Fixed (2026-11-27 — production-readiness review round 2, LLD rev 0.60)

**Money**
- **`BIL-PAY-6`:** one provider invoice settles at most one purchase or plan change. An invoice found with `FindInvoice` that another seat purchase, plan change or add-on purchase already recorded is never voided, deleted or settled for this one, re-checked under the tenant lock; the `invoice.paid` fallback for an unrecorded invoice skips it too.
- **`BIL-PAY-7`:** a purchase is granted only when the invoice's amount paid (or total) and currency equal the purchase's. Otherwise nothing is granted and SEV-2 `BillingPaymentParked` is logged ("provider payment does not match the purchase; operator decision needed"); a callback parks the ledger row as `failed:invoice_amount_mismatch`.
- **Purchase invoices (§8.5.1):** a draft invoice is deleted (new port method `DeleteDraftInvoice`), not voided. Proration lookups (seats, upgrades) match invoices created at or after the purchase (no backward slack) with a positive line for the seats after or the target price; add-ons still match the exact metadata `purchase_id`.
- **Token add-on (§8.7):** the invoice is created with `auto_advance=false`, so an empty draft never becomes a paid 0 invoice; paying it finalises it (B-P23 still works). A draft whose item fails is deleted at once; its id is returned only if the delete fails.
- **Unlinked `invoice.paid` (§8.1.1, §8.15):** no `billing_subscription_id` metadata → `ignored:unknown_subscription`; a Billing subscription linked to a different provider subscription → `ignored:superseded_provider_subscription` (warning, nothing mirrored), except a `cancelled` subscription's `subscription_create` invoice, which retries while a B-P14 reactivation awaits its link.
- **Conversion checkout (§8.1.1):** confirming the payment from `invoice.paid` marks the checkout session `completed`; a completion of an expired session is parked only when its subscription is ended or linked to another provider subscription (the already-linked one → `ignored:already_linked`).
- **Checkout expiry (§13.2):** `purchase-expiry` expires the session at the provider first, outside any transaction, with B-P2's keys; a session the customer completed (`ErrCheckoutCompleted`) stays open for its callbacks; the outcome commits under the lock with a re-read.
- **Idempotent resume (§9.2):** the adjustment and refund resume compares the whole body (adjustment: kind, amount, currency, description, reason; refund: invoice, amount, currency, category, reason) → `422 IDEMPOTENCY_KEY_REUSED`.
- Stripe adapter version `1.1.0` (`adapterSemver`).

**Operations**
- New alert `BillingCronJobNeverSucceeded` (kube-state-metrics `kube_cronjob_status_last_schedule_time` / `kube_cronjob_status_last_successful_time` plus the pushed success stamp; SEV-2 `saga-sweeper`, SEV-3 others, for 15 min; a fresh deploy does not page). `app-alerts.yml` now has 27 rules for 20 alerts.
- A background loop that stops is restarted in-process with backoff (1 s → 5 min) and alerted (`BillingBackgroundLoopStopped`); liveness no longer fails for it, only for the platform-audit runner's `Alive()`.
- `BillingOutboxLag`: the gauge keeps its last value when its query fails; `platform_outbox_errors_total{operation="oldest_pending"}` counts the failures.
- Startup runs the deterministic checks (configuration, Glue schema versions, each enabled queue's `RedrivePolicy` outside dev, a transient lookup retried 3 times) before any listener opens.
- Shutdown order: readiness off → `SHUTDOWN_DRAIN_DELAY` → API drain ∥ workers → every pool closed once with `DrainAndClose` → metrics listener → tracer, logger last; worst case 48 s within 50 s.
- Runbook `operator-review.md` covers the amount-mismatch case and separates the review trigger (`alert=BillingOperatorReviewNeeded`) from `BillingPaymentParked`.

**Deployment and CI security**
- `metrics.scrapeMode`: `plaintext` (default; metrics port `PERMISSIVE`, authorised by `metrics.monitoringCIDRs` or by the NetworkPolicy alone) or `mesh` (`STRICT`, authorised by namespace).
- Staging and prod refuse to render with `PeerAuthentication`, `AuthorizationPolicy` or `NetworkPolicy` disabled.
- HTTPS egress to public addresses, plus `networkPolicy.awsEndpointCIDRs` (server only, `BILLING_AWS_ENDPOINT_CIDRS`) for VPC interface endpoints and optional `networkPolicy.egressGateway`.
- B-W1 rate limit: one bucket per IPv4 and per IPv6 client (`0.0.0.0/0`, `::/0`).
- Migrate hook: ServiceAccount and Secret deleted on success or failure (Helm ≥ 3.19; CI and `release.yml` pin 3.21.4); `MIGRATE_TIMEOUT` 7m and `activeDeadlineSeconds` 480 under Helm's 10 min.
- Kubernetes ≥ 1.30 everywhere (chart `kubeVersion`).
- Workflows: `persist-credentials: false` on checkouts; the image build reads GHCR with `packages: read` and only the `main` push job writes the registry build cache; schema-gov installed from hash-locked requirements (`.github/schema-gov-requirements.txt`) without credentials; `release.yml` documents the `production` environment's deployment-branch rules (`v*` tags and `main` only) and the optional `BILLING_AWS_ENDPOINT_CIDRS` / `BILLING_MONITORING_CIDRS`. The render-guard values come from `release.yml` for production only; a staging deploy must supply them.

**Repository**
- The tracked 83 MB root `server` binary is untracked. `.gitignore` aligned with iam-org-membership's: `.go_private_token`, `.DS_Store`, `.vscode/`, `.claude/worktrees/`, `.tmp/`, and the root-anchored `/server`, `/jobs`, `/migrate`, `/certify`, `/commercial-billing`.
- `.go-arch-lint.yml` restructured in iam-org-membership's layout (`workdir: .`, non-runtime directories excluded, commented components). It now also checks the `cmd/*` composition roots and the embedded `api` package; the component rules are unchanged (LLD §3.2, rev 0.61).
- `.dockerignore` aligned with iam-org-membership's: secrets (`.env*`, `.go_private_token`), `.claude/`, `docs/`, `deploy/`, `scripts/`, Markdown, compose, tests and test artefacts, build outputs and the root-level binaries stay out of the build context (about 600 kB, previously including the 83 MB root `server` binary). Only `go.mod`/`go.sum`, `cmd/`, `internal/`, `pkg/` and `api/` are needed.

**Outstanding**
- Stripe adapter `1.1.0` needs its certification (B-O14 → B-O17 by a second `pci_owner_reviewer`) before Stripe takes new accounts.
- The synchronous paid responses of `ChargeOneOff`, `ChangeQuantity` and `ChangePrice` are not amount-checked (the port results carry no amount).
- ServiceMonitor TLS for `mesh` scrape mode is platform-specific and not rendered by the chart.
- Go-live checks in LLD §20.10 (Pushgateway `honorLabels`, kube-state-metrics CronJob families, AWS endpoint CIDRs, client IP trust, `production` deployment-branch rules).

### Fixed (2026-11-27 — production-readiness review, LLD rev 0.59)

**Money and correctness**
- **B-P2 superseded checkout:** the replaced session is expired at the provider (`ExpireCheckout`, key `bsub:<id>:expire`) before transaction 1; an already completed one answers `409 SUBSCRIPTION_ALREADY_EXISTS`. Transaction 2 re-reads the session, and a session a concurrent B-P2 replaced is expired at the provider and answered `409 CONCURRENT_UPDATE`. Before, a superseded session could still be paid.
- **Callbacks (§8.1.1, §8.15):** a completion of a session Billing expired is parked as `failed:checkout_superseded`, and a first invoice paid for an ended subscription as `failed:paid_after_end` (no retry, SEV-2 log `BillingPaymentParked`, runbook `operator-review.md`). An `invoice.paid` processed before `checkout.session.completed` resolves the subscription from `billing_subscription_id` in the provider subscription metadata, else it is retried instead of ignored. `checkout.session.completed` whose session invoice is already paid confirms the conversion itself.
- **Reactivation (§8.9):** only the first invoice (`subscription_create`) reactivates a `cancelled` subscription; a late payment of an old cycle invoice is mirrored, with no `TenantReactivated`.
- **Purchases (§8.4.1, §8.5.1, §8.7):** a provider error on a charge keeps the purchase or upgrade `pending_payment`. New port method `FindInvoice` finds an invoice Billing did not record (add-on by metadata `purchase_id`; seats and upgrade by subscription, `billing_reason` and amount). `purchase-expiry` and declines void only an `open` / `draft` invoice; a paid invoice settles the purchase, never expires or fails it. Declines void outside the transaction (keys `addon:|seatpur:|planchg:<id>:void`).
- **Idempotency (§9.2):** a retry under the same `Idempotency-Key` after a 5xx resumes the add-on purchase, adjustment or refund row and its provider key; a different body → `422 IDEMPOTENCY_KEY_REUSED`; a concurrent insert → `409 REQUEST_IN_PROGRESS` (new port error `port.ErrIdempotencyKeyTaken`); a row older than 23 h is not replayed.
- **RP-3 (§9.3.2):** `409 optimistic_lock_conflict` and every 5xx are retried.
- **I-18:** `400 invalid_target_plan` now maps to `500 INTERNAL`, as the LLD states.
- **Ledger payload (`BIL-PCI-3`):** metadata limited to `tenant_id`, `billing_subscription_id`, `purpose`, `purchase_id`, `change_id`.
- **saga-sweeper:** alerts overdue sagas before re-running due sagas, which get at most 80% of the remaining job time; the alert write takes the tenant lock (`BIL-CONC-1`), as does B-I1's provider-subscription write.
- **Migration `000007_rls_helper_grants`:** `rls_check_tenant` executable only by `billing_app`, `admin_readonly` and `billing_audit_drainer`; `app_tenant_id` and `log_rls_violation` by no role.
- Outbound calls forward the inbound `X-Request-ID` (`pkg/requestctx`).

**Deployment**
- `terminationGracePeriodSeconds` 60 with a native `preStop` sleep of 10 s (Kubernetes ≥ 1.30); the server's shutdown fits 50 s (worst case 45 s, `cmd/server/lifecycle.go`): readiness fails first, then HTTP, consumers, outbox and audit runner stop in parallel. New `SHUTDOWN_DRAIN_DELAY` (2 s, 0–5 s); `SQS_DRAIN_TIMEOUT` and `OUTBOX_DRAIN_TIMEOUT` capped at 15 s. Probe timeout 6 s; liveness covers the supervised in-pod loops and the audit runner's `Alive()`.
- Pods labelled `app.kubernetes.io/component` `server` / `cronjob` / `migrate`; server selectors select `component=server` only. Istio native sidecars for the server and CronJobs (Istio ≥ 1.24); migrate runs without a sidecar.
- B-I1 identity: the sidecar appends the verified client certificate to `X-Forwarded-Client-Cert` (`APPEND_FORWARD`); `PeerAuthentication` `STRICT` (metrics port `PERMISSIVE`) replaces the `forwardClientCertDetails: SANITIZE_SET` annotation, which applies to gateways only.
- Migrate hook Job: own ServiceAccount `commercial-billing-migrate` (no IRSA) and hook Secret with only `MIGRATION_DATABASE_URL`. Secrets split per workload; `automountServiceAccountToken: false`; CronJob pools `PG_MAX_CONNS` 3, `PG_MIN_CONNS` 0, `PG_SYSTEM_MAX_CONNS` 2.
- NetworkPolicies per workload (CronJob, migrate), istiod 15012 egress. B-W1 rate limit per client IP, optional `gateway.webhook.allowedSourceCIDRs`.
- The chart refuses to render staging / prod with the placeholder account `000000000000`, no IRSA role ARN, empty SNS / tenant queue values or empty `postgresCIDRs`; `release.yml` passes them from `BILLING_*` environment variables.
- Config: `USAGE_BILLING_CONSUMER_ENABLED` (false, BL-OQ-24; queue URL required only when true); required secrets per binary; in Kubernetes an unset `APP_ENV` fails closed.

**Operations and observability**
- `cmd/server` now calls `events.InitMetrics`: platform-events' `platform_*` series were never emitted, so `BillingDLQNotEmpty` and `BillingOutboxDeadLetter` could not fire.
- New gauges `commercial_billing_background_loop_running`, `…_cron_job_last_success_timestamp_seconds`, `…_metrics_snapshot_last_success_timestamp_seconds`, `…_seat_projection_last_run_mismatches`. Snapshot gauges always expose the known statuses (0 included), so the HPA's `status="received"` series never disappears.
- New alerts `BillingQueueBacklog`, `BillingQueueStalled`, `BillingOutboxLag`, `BillingBackgroundLoopStopped`, `BillingMetricsSnapshotStale`, `BillingCronJobNotSucceeding`, with runbooks. `BillingDLQNotEmpty` reads the source queue names; `BillingSeatProjectionDrift` reads the per-run gauge (`repeat="true"`).
- Metrics listener has read, write and idle timeouts.

**Security and supply chain**
- Workflow actions pinned by SHA; `GO_PRIVATE_TOKEN` used only in the download step, then `GOPROXY=off`; AWS through GitHub OIDC (`AWS_ROLE_ARN`); release tags must be on `main`; the registry build cache is written only from `main`; Cosign identities pinned to `ci.yml@refs/heads/main` and `release.yml`.

**Outstanding**
- BL-OQ-29: `OUTBOX_MAX_ATTEMPTS` stays 5 (HLD §9.3 owns it). Recommended 10 with `OUTBOX_RETRY_BACKOFF=30s` and `OUTBOX_MAX_RETRY_BACKOFF=5m`: today an SNS or Glue outage dead-letters every row in about a minute.
- The SEV-2 `BillingPaymentParked` page needs a Loki rule (observability team) on `alert="BillingPaymentParked"`.

**Found, owned by other teams** (BL-OQ-28, `docs/lld/billing-open-items.md` §4.4)
- Entitlements F-5 (critical): its SQS consumer has no Glue decode codec, so every Glue-framed Billing event would be retried and dead-lettered once Billing publishes Glue-framed events (staging, prod); dev-like environments publish plain JSON.
- Entitlements F-1 / F-2 still open: every add-on purchase gets `503 ENTITLEMENTS_UNAVAILABLE`.
- Entitlements F-6: a `TenantPlanChanged` processed before Core applies the plan is never corrected.
- Realm Provisioner: queue named `iam-billing-realm-q` in its IaC example, `billing-realm-q` in Billing's AsyncAPI.

### Added (2026-11-27 — deploy references)

- **`deploy/iam/`** (`README.md`, `policy.json`, `policy.tf.example`): the least-privilege IRSA policy for `system:serviceaccount:billing:commercial-billing`.
  - **Grants:** SNS publish to `billing-events`; SQS consume on `tenant-billing-q` / `usage-billing-q`; `SendMessage` to their DLQs only; Glue read on the `billing-events` registry.
  - **Explicitly out of scope:** S3, KMS, Secrets Manager, CloudWatch, and Glue writes, which belong to the CI principal.
- **`deploy/monitoring/prometheus-adapter-rule.yaml`:** the External Metrics rule the HPA's `commercial_billing_webhook_backlog` metric needs. It takes `max` across pods, since every pod reports the same backlog.
- **`deploy/monitoring/schema-registry-alerts.yml`** and runbook `docs/runbooks/schema-registration.md`: four `sev3` alerts on the Glue registration pipeline (`BillingSchemaRegistrationFailed`, `…BreakingChangeBlocked`, `…RegistrationSpike`, `…VersionChurn`).
  - `schema-registry.yml` now records the diff's breaking count and runs `schema-gov metrics`, which pushes to the Pushgateway when `PUSHGATEWAY_URL` is set.
  - `helm-check` runs promtool on the file.
- **`deploy/monitoring/dashboards/platform-audit.json`:** the shared "Platform audit delivery" dashboard, templated on `service`. Its recording rules are in `platform-audit.rules.yml`.

### Added (2026-11-27 — CI/CD pipeline)

- **CI/CD pipeline** (`.github/`), modelled on the IAM services'.
  - **`ci.yml`:**
    - reusable `validate-test.yml`: race tests, every suite with the ≥ 96% coverage gate, arch-lint, OpenAPI drift, schema sync;
    - reusable `validate-quality.yml`: fmt, tidy, vet, lint, guards, metrics-lint, govulncheck, Dockerfile digest pins, Helm;
    - the image: Hadolint, a cached build, Trivy with SARIF and a CycloneDX SBOM, smoke tests;
    - a PR summary comment;
    - on `main`, a GHCR push signed and verified with Cosign.
  - **`release.yml`:** tag and CHANGELOG checks, Linux binaries, the **provider-certification gate** (LLD §14.6, `BIL-PROV-2`), the production Glue schema check, a signed semver image with SBOM and provenance, a Helm deploy gate with a 5xx check and rollback, and the GitHub Release.
  - **`schema-registry.yml`:** validate, diff against the registry (fails on a breaking change), register in Glue `billing-events`, verify.
  - **`changelog-check.yml`.**
  - **Scripts:** `.github/scripts/*`.
  - **Repository files:** `CODEOWNERS`, a PR template, `SECURITY.md`, issue templates, `.trivyignore`.
- The `Dockerfile` base images are pinned by digest. The runtime image moves from `distroless/static-debian12` to **`static-debian13`**: the newest Debian 12 build still carries fixed `ca-certificates` and `tzdata` advisories (DLA-4845-1, DLA-4792-1, DLA-4854-1, DLA-4867-1), which fail the Trivy gate. The binaries trust that CA bundle for TLS to Stripe, IAM and AWS.
- **Git hooks** (`.githooks/`, installed by `make setup` / `make install-hooks`).
  - `pre-commit`: refuses a staged `.env`, then runs tidy, fmt-check, lint, guards and openapi-check.
  - `pre-push`: `make trivy`. Skip it once with `SKIP_TRIVY=1`.

### Fixed (2026-11-27 — five bugs found by the coverage suites, LLD rev 0.58)

- **Concurrent first checkout or signup failed instead of continuing** (`app/conversion.go`, `app/direct_signup.go`).
  - **Cause:** the account was inserted without re-checking under the tenant lock. The losing request then "recovered" from the unique violation with a read on the transaction the violation had aborted.
  - **Fix:** the account is now re-read under the lock first.
    - A losing B-P2 continues like a second checkout: the earlier incomplete subscription is abandoned (§8.1.3).
    - A losing B-I1 answers `409 SUBSCRIPTION_ALREADY_EXISTS` with the winner's id.
    - A violation that can still occur (a writer outside the lock) is a retryable `409 CONCURRENT_UPDATE`.
  - **Tests:** `TestStartCheckoutConcurrentFirstCheckout` (which had asserted the failure) and the new `TestDirectSignupAccountCreatedConcurrently`.
- **Stripe `409` treated as permanent** (`provider/stripe/adapter.go`). An in-flight request with the same idempotency key (`409`, `idempotency_key_in_use`), which stripe-go retries, was mapped to `ErrIdempotencyMismatch`, a terminal error that pages. It now maps to `ErrProviderUnavailable`, so the caller retries with the same key. LLD §18.8 is corrected.
- **Dispute and fraud-warning lookup error dropped** (`provider/stripe/api.go`). A failed invoice-payments lookup is now returned, so the callback is retried instead of being applied without its invoice. That miss would have skipped the CD-10 conversion-payment check.
- **`VerifyPrice` ignored `interval_count`.** A 3-monthly price is now refused for a monthly plan (B-O11, B-O12).
- **Certification `decline` case panicked** (`certify/cases.go`) on a nil evidence map when the signup failed. It now reports the signup error; its test now asserts the real error instead of the panic.

### Added (2026-11-27 — statement coverage from 74.2% to 98.7%)

- **Coverage:** 98.7% of statements over every package (8,661 of 8,774), and 99.2% over `internal/` and `pkg/` (from 74.2% and 78.2%), measured with every suite together (`make cover-all`).
- **New `make cover-gate`:** fails below `COVERAGE_MIN=96` over `internal/` and `pkg/`.
- **`make test-integration` and `cover-all`:** now include the integration-tagged tests that live beside the code (`internal/...`, `cmd/...`). They run at most 4 packages at once (`INT_PARALLEL`), because every package starting its own containers at the same time overwhelmed an 8 GB Docker.
- **New suites:**
  - `test/scenarios/jobs` covers CronJobs, workers, the price book and certification.
  - `test/scenarios/lifecycle` covers conversion, direct signup, cancellation, dunning and suspension.
  - `test/scenarios/commerce` covers refunds, disputes, reversal, plan change, seats, add-ons, tenant reads, operator views and reconciliation.

  All three use the real `Service` on Postgres 17 with fault injection on repositories, events, audit, the lock and the provider. They assert database state, money amounts, provider calls and idempotency keys, outbox events and audit rows.
- **Further tests:**
  - in-package provider tests against a fake Stripe API: request shapes, idempotency keys, every error mapping;
  - `internal/certify` and `cmd/{certify,jobs,migrate,server}` tests, including a full `certify run` on stripe-mock and a `run()` of the server through its lifecycle;
  - adapter, domain, config and bootstrap unit tests;
  - more `test/postgres` cases.
- **Remaining uncovered statements (113):**
  - mostly `cmd/server` start-up failure paths, which need a separate process because gincommon's metrics registry is process-wide;
  - code that can only run with a live Stripe account;
  - defensive branches that database constraints make unreachable.
- **Bugs the new tests found (fixed the same day; see Fixed, LLD rev 0.58):**
  - recovery after a concurrent first checkout or signup runs on an aborted transaction (`app/conversion.go:155`, `app/direct_signup.go:132`, `:155`);
  - the Stripe adapter maps HTTP 409 (request in progress) to a terminal error (`provider/stripe/adapter.go:125`);
  - the dispute and fraud-warning payment lookup drops a transient error (`stripe/api.go:668`);
  - `VerifyPrice` ignores `interval_count` (`stripe/api.go:895`);
  - the certification decline case panics on a nil map when signup fails (`certify/cases.go:830`). Its test asserts the panic, with a comment.

### Added (2026-11-27 — end-to-end suite over HTTP)

- **New `test/e2e`** (tag `integration`, `make test-e2e`, also run by `make test-integration`). It drives the production router and gincommon middleware chain, the tenant, internal, operator and webhook route groups (wired as `cmd/server` wires them), the real `app.Service` and repositories, on Postgres 17 through the production roles. Only the outbound world is faked. 26 tests:
  - **Error shape:** every failure kind answers an RFC 9457 problem; `required_permission` is named; validation lists fields without echoing values; the 64 KiB body limit; `415` on non-JSON.
  - **Security:**
    - tenant isolation (path tenant and RLS);
    - the role → permission matrix;
    - `commercial-system` refused inbound;
    - the operator gate across dev, closed and live;
    - the B-I1 XFCC principal (including a forged first element), key format and tenant match;
    - B-W1 signature, ledger-first, redelivery and the customer-mapping tenant;
    - no card data in responses.
  - **Flows:**
    - direct signup with Billing-id provider keys, no events and a completed idempotency record;
    - replay and a different body under the same key;
    - eight concurrent duplicates producing exactly one charge;
    - B-P1 permissions per role;
    - cancel and resume with optimistic locking;
    - seat purchase with its outbox event;
    - billing contact;
    - the B-O7 operator view.
  - **Infrastructure:** probes, API documents, feature flags unregistering routes, every catalogue route mounted, unmatched routes as problems.
- **New `test/testkit`:** the shared harness (Postgres 17 container with migrations and production roles, seed data, recording fakes for the provider with a test webhook signature, Core, Realm Provisioner and Entitlements, and the `Service` constructor).
- **Mutation-checked:** disabling the path-tenant guard or the `commercial-system` rejection makes the matching tests fail. The first version of the `commercial-system` test passed without its guard (a later check refused the request); it now holds a role that would otherwise be admitted.
- **Corrections the suite surfaced in the documentation:**
  - B-P7 answers `202`, not `201` (`ARCHITECTURE.md`);
  - the idempotency replay is the same JSON document, not the same bytes, because `idempotency_records.response_body` is `jsonb` (`ARCHITECTURE.md`, `.claude/key-files.md`). LLD rev 0.42 still says "byte for byte".
- **depguard:** the `database-boundary` rule exempts `test/` harness code.

### Added (2026-11-27 — service documentation)

- **`README.md`** replaces the two-line placeholder:
  - service overview, and the 45 endpoint IDs with idempotency rule and permission;
  - errors and validation, and integration notes for every partner service;
  - local development and API calls, and an end-to-end events walkthrough on floci;
  - every configuration key with its code default;
  - security, observability, deployment, CI, Docker and cross-service dependencies.
- **`ARCHITECTURE.md`:**
  - layer model and package dependency graph (mirroring `.go-arch-lint.yml`);
  - request, B-I1, write, saga and webhook flows;
  - cache strategy, data model, event flow, RLS, concurrency, failure domains, key invariants, deployment and testing;
  - a consumer checklist, the schema lifecycle and a threat model.
- **`CHANGELOG.md`:** this file.
- **`VERSIONING.md`:**
  - SemVer, and what counts as the runtime contract;
  - the provider adapter version, which is bound to certification;
  - the current release blockers;
  - consuming a release, and the maintainer process (marking what isn't automated yet);
  - the compatibility matrix.
- **`Makefile` reorganised** into sections, with a grouped `make help`. Existing targets keep their behaviour.
  - `vet` and `lint` also run with every test build tag (`integration,helm`).
  - New targets:
    - `setup`, `godoc`, `mod-verify`, `vuln-check`;
    - `openapi` / `openapi-check`;
    - `test-unit`, `test-postgres`, `test-flows`, `test-bus`, `test-stripemock`, `test-helm`, `race`;
    - `cover-all`, `cover-func`, `cover-html`;
    - `docker-reset`, `docker-build`, `trivy`, `pin-base-images`;
    - `certify-adapter-version`;
    - `schema-pull`, `schema-diff`, `schema-register`, `schema-verify` (Glue `billing-events`, the same by-definition lookup the server does at startup).
- **`CONTRIBUTING.md`:**
  - prerequisites, setup and project layout;
  - step-by-step recipes for domain logic, use cases, endpoints, migrations, produced and consumed events, outbound calls, configuration, metrics, alerts and CronJobs;
  - testing requirements and canonical tests;
  - guardrails with what enforces each one;
  - a documentation update checklist, branch naming, the PR checklist, commit style and deployment.
- **Discrepancies the documentation records rather than repeats:**
  - LLD §6's price-book and I-11 display caches are not implemented;
  - the Glue encoder is Billing's own, because platform-events ships only a decoder;
  - `adapters/observability` still names OpenTelemetry types.

### Fixed (2026-11-27 — `BillingOutboxDeadLetter` could never fire, LLD rev 0.57)

- **The outbox dead-letter alert queried a metric that does not exist.**
  - **Before:** `BillingOutboxDeadLetter`, its runbook, LLD §11.5 and `registry-proposals.md` read `platform_outbox_dead_letters`. That name is in no registry and no library emits it, so a `billing.events` row reaching the dead letters would never have paged.
  - **Now:** the alert reads `sum(increase(platform_dlq_messages_total{service="commercial-billing",operation="outbox_publish"}[24h])) > 0`. That is platform-events' approved count of rows moved to `outbox_dead_letters` (`metric_status: approved`).
  - **Trade-off:** the registry has no dead-letter backlog gauge, so the alert stays firing for 24 h after the last dead letter. The runbook closes the incident only when the table is empty.
- **New test `TestReferencedPlatformMetricsAreRegistered`:** every `platform_*` name in alerts, recording and SLO rules, the dashboard, HPA values and runbooks must be a registry entry that is neither deprecated nor removed. gincommon's `metricslint refs` checks only names with a series suffix, so a gauge emitted by a library slipped through. The test failed on exactly the two references above before the fix.
- **New `make metrics-lint`:** runs the observability standard's compliance tests (also part of `make test`).
- **Audit result, no other change:** Billing already met the Enterprise Platform Observability Standard:
  - Tier 1 registry names only;
  - no Tier 2, since nothing is ratified;
  - Tier 3 `commercial_billing_*`;
  - identity labels injected centrally;
  - high-cardinality labels refused.

### Changed (2026-11-27 — RFC 9457 problems are also *read* through platform-gincommon, LLD rev 0.56)

- **`httpx.Call` parses a callee's error answer with gincommon's `problem.Decode`.** This covers Core, Realm Provisioner and Entitlements; before, a one-field struct read `errorCode`. A legacy `application/json` body carrying an `errorCode` is still read. `Accept` now names `application/problem+json`. Test: `TestCallReadsProblemErrorCode`.
- **The idempotency middleware reads its captured response with `problem.Decode`** to detect `409 REQUEST_IN_PROGRESS`.
- **`check-problem-details.sh` now also fails on:**
  - service-owned error DTOs or problem parsers on the HTTP error path (`errorCode` / `validationErrors` JSON tags; `ErrorResponse`, `ApiError`, `ProblemDetails`-style types);
  - `recover()` in the HTTP adapters.
- Error codes, statuses and the wire contract are unchanged.

### Changed (2026-11-27 — events, outbox and dedup stay behind the platform-events boundary, LLD rev 0.55)

- **The audit found no bypass,** so no code change was needed. Every path already used platform-events:
  - `events.NewEnvelope`, `outbox.EnqueueOrdered`, the runner and `PrunePublished`;
  - the SNS publisher, the SQS consumers and DLQ forwarding;
  - `inbox.Store.Process` and `Prune`;
  - `ApplySchema` and `GlueDecodeCodec`.
- **depguard `events`:** now denies the SNS and SQS SDKs everywhere (`adapters/eventbus` included), and AWS SDK v1.
- **New depguard rules:**
  - `events-glue` limits the Glue and AWS config SDKs to `adapters/eventbus`;
  - `events-boundary` limits `platform-events` to `adapters/eventbus`, `adapters/postgres`, `adapters/consumer`, `bootstrap`, `certify` and `cmd/*`.
- **`check-outbox-access.sh`** now catches every statement form on `outbox_events`, `outbox_dead_letters` and `processed_events`: TRUNCATE, COPY, ALTER, LOCK, MERGE and REFERENCES, including schema-qualified and quoted names.
- **Remaining exception:** the Glue **encode** codec (`adapters/eventbus/glue_codec.go`), until platform-events ships an encoder.

### Changed (2026-11-27 — database access stays behind the platform-pgcommon boundary, LLD rev 0.54)

- **Repositories classify database errors only with pgcommon's helpers:**
  - `IsUniqueViolation` and `IsCheckViolation`;
  - the price-book exclusion constraint by `pgcommon.ConstraintName`.

  This replaces hand-coded SQLSTATE literals (`"23505"`, `"23514"`, `"23P01"`) in six repositories.
- **New port error `port.ErrAccountExists`.** `AccountRepo.Create` returns it when the tenant already has an account. The conversion (B-P2) and direct-signup (B-I1) use cases test it with `errors.Is`, instead of inspecting a SQLSTATE in the app layer. Behaviour is unchanged. Test: `TestBIL_OPS_11_AccountExistsIsAPortError`.
- **depguard:**
  - new rule `database-boundary` limits `platform-pgcommon` to `adapters/postgres`, `bootstrap`, `certify` and `cmd/*`;
  - rule `database` also denies `golang-migrate`, `goose`, `gorm` and `sqlx`.
- **New guard `check-pgcommon.sh`** (in `make guards`) fails on:
  - SQLSTATE literals;
  - hand-rolled `SQLState()` interfaces;
  - hand-written session settings (`set_config`, `SET LOCAL`, statement and lock timeouts) outside migrations and tests.

### Changed (2026-11-27 — metrics through platform-gincommon with no exception, LLD rev 0.53)

- **`adapters/metrics` no longer imports Prometheus.** Collectors are gincommon's types (`gincommon.CounterVec`, `GaugeVec`, `HistogramVec`, `Counter`, `Gauge`, `Registerer`) built with its constructors.
- **Shared histogram:** `platform_dependency_request_seconds` is registered before the event bus is built, and platform-events reuses the same collector.
- **CronJob Pushgateway push without the Prometheus push library:**
  - it renders the text exposition `gincommon.MetricsHandler` serves;
  - keeps the job's own `commercial_billing_*` series;
  - sends a plain HTTP `PUT` with a 10 s timeout.

  Tests: `TestFilterExposition`, `TestPushRunReportsGatewayError`, plus the existing `TestPushRun`.
- **Lint:**
  - depguard rule `metrics` denies `github.com/prometheus` in all production code;
  - `logrus` and `zerolog` join the denied loggers;
  - forbidigo denies `fmt.Print*`, `print` / `println` and `gin.Default` / `gin.Logger*`.
- **Remaining exception:** `adapters/observability` still names OpenTelemetry types, for span attributes, span links and the log span id. gincommon has no helper for them yet.

### Added (2026-11-27 — Claude Code project setup)

- **`.claude/` topic notes:**
  - `CLAUDE.md`, `key-files.md`, `development-guide.md`;
  - `api-and-events.md`, `flows-and-concurrency.md`, `operations.md`.
- **Hooks:**
  - a PreToolUse guard blocks edits to generated files (`docs/swagger/openapi.json`, `internal/adapters/eventbus/schemas/*.json`, `docs/observability/metric-registry.md`) and to `.env`;
  - `gofmt` runs after Go edits.
- **The `/ci-local` skill.**
- **Three read-only reviewer agents:** `contract-checker`, `invariant-reviewer` and `docs-consistency-reviewer`.

### Changed (2026-11-27 — B-I1 response table complete after the Signup BFF reply, LLD rev 0.52)

- **§5.4.2 now lists every code B-I1 returns:**
  - added `409 REQUEST_IN_PROGRESS`, `409 PROVIDER_OPERATION_UNSUPPORTED`, `422 CURRENCY_MISMATCH` and `403 INSUFFICIENT_ROLE`;
  - `409 SUBSCRIPTION_ALREADY_EXISTS`: the BFF never provisions with the returned id (§5.4.2 and the §8.3 failure table);
  - new note on the BFF's retry behaviour.
- **Hand-off documents** in `docs/handoff/`: `bl-oq-8-signup-bff.md` (to Web / growth) and `bl-oq-8-billing-reply.md` (answers to the BFF's questions). Removed on 2026-11-27, with `docs/billing-implementation-prompt.md`; the outcome is recorded in LLD §5.4.2 and `docs/lld/billing-open-items.md` (BL-OQ-8).
- **BL-OQ-8 status:** `bff-signup` PR #6 merged (`c2e9a1d`), not yet in staging. The Pact contract and the staging Test-Clock E2E are pending.
- No Billing code change.

### Added (2026-11-26 — Entitlements contract test for `TenantQuotaAddOnChanged`, LLD rev 0.51)

- **`test/contract/entitlements_addon_test.go` checks three things:**
  - schema compatibility both ways: Billing's canonical schema guarantees everything Entitlements' consumed schema requires or constrains, and every resource Billing may send has an Entitlements limit;
  - every produced payload decodes into Entitlements' inbound structs and meets the rules its consumer applies;
  - Billing's domain rejects the payloads Entitlements cannot apply.
- **Vendored schema:** Entitlements' consumed schema is vendored from `dc9b654` under `test/contract/testdata/consumers/commercial-entitlements/`.
- **New workflow `.github/workflows/contract-live.yml`** runs the suite daily, on PRs and on dispatch against Entitlements' `main`, and warns when the vendored copy drifts. `CONTRACT_CONSUMERS_DIR` points the suite at any schema copy.

### Fixed (2026-11-26 — refund `purchase_ref` must be a UUID, LLD rev 0.51)

- **`TenantQuotaAddOnChanged.Validate` now rejects a refund whose `purchase_ref` is not a canonical UUID.** Entitlements decodes it as a UUID, so such an event could never have been applied. The contract test found the gap. The Glue schema is unchanged; the rule is recorded as a producer guarantee in the contract test.

### Changed (2026-11-26 — Billing → Entitlements identity and header contract, LLD rev 0.50)

- **§10.2 states the contract** for `GET /api/v1/internal/tenants/:id/entitlements`, agreed with Entitlements as F-2:
  - XFCC principal `cluster.local/ns/billing/sa/commercial-billing`;
  - the header table;
  - fail-closed rules and verification.

  The build gap (`X-Request-ID`) is recorded.
- **W-8, W-9 and W-10 approved:**
  - add-on events published only on a confirmed purchase or refund;
  - fresh eligibility on purchase, with caching only for pack discovery;
  - least-privilege egress to the one eligibility `GET`.
- No code change.

### Changed (2026-11-26 — open items in one file, LLD rev 0.49)

- **The ten working documents in `docs/lld/` are consolidated** into [`docs/lld/billing-open-items.md`](docs/lld/billing-open-items.md). It records what each team still owes, IAM's 2026-11-26 status, the approvals and the go-live tracker. `docs/lld/` now holds only the LLD and that file. No code change.

### Changed (2026-11-25 — conversion reversal: plan, seats and BL-OQ-27, LLD rev 0.45, 0.47, 0.48)

- **Who resets what after a reversal:**
  - Billing sends no `billing.events` after a reversal.
  - Org & Membership resets `plan` (to the recorded trial plan) and `licensed_seats` (to the trial allowance) when it applies RP's `TrialReactivated{reason: conversion_revert}`.
- **Guarantee recorded:** no Billing seat event follows a reversal. The delayed `BIL-EVT-6` event is cancelled for an `ended` subscription.
- **Add-ons:** a reversal does not undo them. The operator refunds add-on invoices since conversion through B-O3 (category `fraud`), which emits `TenantQuotaAddOnChanged{reason: refund}`. The runbook `reversal-decision.md` is updated.
- **BL-OQ-27:** Org & Membership PRs #69–#71 are merged (not deployed). A reversed direct signup becomes a trial of its signup plan. No Billing change was needed.

### Fixed (2026-11-25 — a reverted tenant can convert again, LLD rev 0.46)

- **Reconversion after an RP-4 reversal was refused.**
  - **Before:** RP-4 gives the tenant a new trial, but Billing does not consume `TrialReactivated`. `billing_accounts.iam_lifecycle` stayed `active`, so B-P2 and B-O1 answered `409 SUBSCRIPTION_ALREADY_EXISTS`, and B-P1 showed the tenant as not on trial.
  - **Now:** B-O8's final commit sets `iam_lifecycle = 'trial'`, clears `iam_suspension_source` and advances `iam_last_event_at` to the commit time, so lifecycle events stamped before the reversal are skipped (`BIL-EVT-3`). An offboarded account is left unchanged.
- No new event, queue, schema or config.

### Removed (2026-11-24 — legacy metric names, LLD rev 0.44)

- **The four unratified `commercial_*` names of earlier revisions are no longer emitted:** `commercial_purchase_confirmation_to_event_seconds`, `commercial_events_emitted_total`, `commercial_operator_actions_total` and `commercial_cross_tenant_job_runs_total`. Their Tier 3 `commercial_billing_*` equivalents replace them.
- **No compatibility period:** no environment is deployed, so nothing read the old names. `OBSERVABILITY_LEGACY_METRICS` is gone.
- **After the first deployment,** renames follow the standard's process: parallel emission, migrate consumers, deprecate, remove.

### Changed (2026-11-24 — metrics on the Enterprise Platform Observability Standard, LLD rev 0.43)

- **The three tiers:**
  - Tier 1 `platform_*`: registry names only, through gincommon's shared constructors.
  - Tier 2 `commercial_*`: none.
  - Tier 3 `commercial_billing_*`: everything else, with gincommon's validated constructors.
- **Ratification submission:** [`docs/observability/registry-proposals.md`](docs/observability/registry-proposals.md), with semantics, labels, values and aggregation for the Commercial domain candidates and the proposed platform entries Billing relies on.
- **New observability assets:**
  - recording rules and SLO definitions for §11.1, with burn-rate alerts;
  - the "Commercial / Billing" Grafana dashboard (chart ConfigMap);
  - the generated inventory [`docs/observability/metric-registry.md`](docs/observability/metric-registry.md) (`make metrics-inventory`).
- **CI:**
  - `metricslint` on the scrape;
  - `metricslint refs` on every rule, dashboard, HPA value and runbook;
  - every `commercial_*` reference exposed and not deprecated;
  - inventory drift, promtool, and chart copies of every rule file.

### Changed (2026-11-24 — RFC 9457 problems only through platform-gincommon, LLD rev 0.42)

- **New invariant `BIL-API-6`:** every error response is produced by gincommon (`AbortWithProblem`, `ClassifyError`, `BindingError`). `domain.DomainError` and `NotImplementedError` convert themselves to `*problem.Error`, with one `problem.Type` per §17 code (`https://errors.bcbpsolutions.com/commercial/<code-kebab>`).
- **Billing defines no problem model, error DTO, recovery middleware or validation mapper.** Unmatched routes and methods, recovered panics and failed probes are gincommon problems too.
- **Deliberate local exceptions:**
  - the `Retry-After` header;
  - the per-route JSON decode (B-I1 tolerates unknown fields);
  - the byte-for-byte idempotency replay.
- **New guard `check-problem-details.sh`** in `make guards`.

### Changed (2026-11-24 — events, outbox and dedup only through platform-events, LLD rev 0.41)

- **New invariant `BIL-OPS-2`:**
  - events are built with platform-events' envelope and enqueued with `outbox.EnqueueOrdered`;
  - published by its runner and SNS publisher;
  - consumed with its SQS consumers, DLQ publisher and `inbox.Store`;
  - configured through its `config` package.
- **Billing's own versions are removed:** the outbox and `processed_events` dedup code and the direct SNS, SQS and Glue SDK calls (except the Glue encode codec).
- **New guard `check-outbox-access.sh`** and depguard rule `events`.

### Changed (2026-11-24 — logs, metrics, traces and the database only through the platform libraries, LLD rev 0.40)

- **New invariant `BIL-OPS-10`:** the app layer uses `port.Tracer`, implemented on gincommon's tracer.
  - Outbound HTTP (`httpx`) uses gincommon span tracers, `InjectTraceContext` and the shared `platform_dependency_request_seconds`, replacing `otelhttp`.
  - CronJobs no longer keep their own registry.
  - The logger is gincommon's everywhere.
- **New invariant `BIL-OPS-11`:**
  - pools from `pgcommon.NewPool` in `pgadapter.OpenPools`;
  - settings from `pgcommon.ConfigFromEnv`, which also applies `PG_STATEMENT_TIMEOUT` and `PG_LOCK_TIMEOUT` (correcting rev 0.38's "not yet wired");
  - statements in `pgcommon.RunInTx*` on pgcommon's types.
- **depguard rules `observability` and `database`.**

### Added (2026-11-24 — Phase 8: provider certification suite, LLD rev 0.39)

- **`cmd/certify`** runs the versioned suite `cert-1.0` through Billing's real app layer, against a throwaway `certify_<run>` database. It has 30 required cases, and each test-mode customer is on a Stripe Test Clock.
  - Subcommands: `run`, `submit` (B-O14 → `pending_review`), `review` (B-O17, a second `pci_owner_reviewer`), `check` (release gate, `CERTIFY_CHECK_DSN`), `adapter-version`.
- **`make certify-rehearsal`** runs the suite against stripe-mock. The record carries `provider_account_ref: "stripe-mock"`, and `certify submit` refuses it.
- **`make check-first-deploy ENV=…`** checks the LLD §19.1 first-deployment order, read-only.

### Added (2026-11-24 — Phase 7: jobs, observability, deployment, LLD rev 0.37, 0.38)

- **`cmd/jobs` with the ten CronJobs of §13.2:**
  - `saga-sweeper`, `seat-renewal`, `downgrade-apply`, `purchase-expiry`, `seat-projection-check`;
  - `pii-minimisation` (never deletes a row, `BIL-OPS-9`);
  - `outbox-prune`, `processed-events-prune`, `renewal-repricing`, `idempotency-prune`.
- **Shared composition in `internal/bootstrap`.**
- **Pushgateway:** new key `PUSHGATEWAY_URL`; each job's metrics go there, grouped by `job=<cronjob name>`.
- **Reconciliation auto-repair (B-O5):**
  - a `status_mismatch` where the provider has ended the subscription is repaired through a ledger row `recon:<run_id>:<provider_object_id>`, which the normal processor re-reads;
  - a missing event is ledgered from the provider's event listing.
- **Renewal top-up:** applies the quantity even when the invoice is unpaid (`QuantityChange.KeepIfUnpaid`).
- **Observability:**
  - metrics, OTel tracing with span links over events, and log correlation;
  - label renames to the platform vocabulary: `result` on webhooks, RP-3 attempts, seat changes and add-on purchases; `saga_state` on sagas in flight.
- **Deployment:**
  - alert rules and the Helm chart: namespace `billing`, NetworkPolicy and Istio policies, `forwardClientCertDetails: SANITIZE_SET`, HPA, PDB, migrate hook Job, CronJobs, tenant and operator `HTTPRoute`s listing B-O1…B-O17;
  - `make helm-check` as its own CI job.
- **Runbooks:** one per alert in `docs/runbooks/`, plus the Stripe Test Clock rehearsal (`scripts/testclock`, `make testclock`).

### Added (2026-11-24 — Phase 6: business flows, LLD rev 0.35, 0.36)

- **Outbound clients:** Core (I-11, I-18), Realm Provisioner (RP-3, RP-4, RP-11) and Entitlements, all as `commercial-system`. Also AL-5 audit through platform-audit in outbox mode.
- **Conversion:**
  - the trial → paid saga (B-P2, B-O1), with RP-3 and `TenantConverted` handling;
  - direct paid signup (B-I1) with 3-D Secure;
  - the invoice mirror.
- **Plan change** (B-P3–B-P5), with an I-18 re-check at effect.
- **Seats:**
  - seat purchase with fallback proration and below-minimum deferral (B-P6–B-P9);
  - scheduled reduction and renewal top-up (B-P10, B-P11).
- **Lifecycle:**
  - cancellation, dunning, recovery and reactivation (B-P12–B-P14);
  - operator suspension with auto-pause, a retry freeze and held drafts (B-O10, B-O16, `BIL-SUB-7`).
- **Token add-ons** (B-P19–B-P23) with a fresh Entitlements check that fails closed.
- **Tenant reads, payment methods and billing contact:** tenant reads, payment-method setup (B-P15, B-P16) and billing contact (B-P25, B-P26).
- **Operator money and record-keeping:**
  - adjustments, refunds and disputes (B-O2, B-O3), and conversion reversal (B-O8);
  - the price book (B-O11, B-O12, with `VerifyPrice`, `422 PROVIDER_PRICE_MISMATCH`), webhook replay (B-O13) and the certification routes (B-O14, B-O15, B-O17);
  - operator views (B-O4, B-O6, B-O7, B-O9) and reconciliation runs (B-O5).
- **Ordering corrections (rev 0.35):**
  - `EnsureCustomer` runs before the first account insert;
  - `checkout_sessions` stores a `pending:<session_id>` placeholder;
  - the renewal's I-11 read and top-up move out of the `invoice.paid` transaction into `seat-renewal`.
- **New invariant `BIL-AUD-1`:** a global change and its AL-5 entry commit in one `billing_system` transaction (migration `000006`).
- **B-P16:** the new default payment method is applied by the lifecycle follow-up worker, outside any transaction.

### Added (2026-11-24 — Phase 5: HTTP API, LLD rev 0.34)

- **The route table for the §5.3 catalogue:** 26 tenant routes, B-I1 and 17 operator routes, with B-W1 already mounted. Each has its method, path, permission and `Idempotency-Key` rule.
- **`app/authorizer.go`:**
  - `RejectSystemCaller` (`BIL-AUTH-4`), `RequireTenantMatch` (`BIL-API-2`), `RequirePermission` (`BIL-AUTH-1`, `BIL-AUTH-7`);
  - `RequirePlatformOperator` with the `OPERATOR_PATH_LIVE` gate (`BIL-AUTH-6`), `RequirePCIReviewer` (B-O17);
  - `RequireBFFCaller`, with the principal taken from `X-Forwarded-Client-Cert` (`BIL-AUTH-3`).
- **The idempotency middleware** (§9.2).
- **Binding and validation:** strict JSON binding, §10.4 validation, 64 KiB bodies, `415` on non-JSON.
- **The OpenAPI 3.1 document,** generated from the route table (`GET /openapi.json`, `docs/swagger/openapi.json`, `TestOpenAPIGolden`).
- **Clarifications (rev 0.34):**
  - new setting `OPERATOR_PATH_LIVE` (default `false`);
  - `validationErrors[]` uses gincommon's `{field, message}` shape;
  - the B-I1 caller comes from XFCC.

### Added (2026-11-23 to 2026-11-24 — Phases 3 and 4: providers, webhooks, events, LLD rev 0.33)

- **Phase 3 — providers and webhooks:**
  - the `PaymentProvider` port (§3.4) and the `manual` adapter;
  - the Stripe adapter on stripe-go **v87.2.0** (Stripe API `2026-11-18.endive`, adapter version `1.0.0+stripeapi.2026-11-18.endive`);
  - the provider registry with the certification gate (`BIL-PROV-1`–`BIL-PROV-4`);
  - B-W1 and the ledger processor (`BIL-PAY-1`–`BIL-PAY-5`).
- **Phase 4 — events:**
  - `api/asyncapi.yaml` and the six produced schemas, extracted with schema-gov 0.4;
  - Glue codecs and the ordered outbox publisher on `billing-events`;
  - the `tenant-billing-q` and `usage-billing-q` consumers with inbox dedup and DLQ forwarding;
  - the delayed-emission worker (`BIL-EVT-6`);
  - floci bus tests and `scripts/init-floci.sh`;
  - contract tests against Core's, Realm Provisioner's and Audit's consumed schemas.

### Added (2026-11-23 — Phases 0 to 2: scaffolding, domain, schema, LLD rev 0.31, 0.32)

- **Phase 0 — scaffolding:**
  - module `github.com/BCBP-SOLUTIONS-FZC-LLC/commercial-billing-service`, Go 1.26.11;
  - `platform-gincommon/v2` v2.7.0 (the first release with the `commercial` domain), `platform-events/v2` v2.3.0, `platform-pgcommon/v2` v2.0.2, `platform-audit` v0.1.2;
  - configuration loading and validation (§12), the server skeleton with probes, golangci-lint (forbidigo bans), `.go-arch-lint.yml`, `check-outbox-access.sh`;
  - docker-compose (Postgres 17, PgBouncer, floci, stripe-mock), the distroless non-root `Dockerfile`, the CI workflow and `docs/invariants-coverage.md`.
- **Phase 1 — domain model** (standard library only):
  - `Money` with ISO 4217 exponents;
  - transition tables for subscriptions, sagas, purchases, plan changes and the lifecycle;
  - the permission map;
  - the fallback proration calculator with the §14.1 golden tests;
  - the §17 error catalogue.
- **Phase 2 — schema and repositories:**
  - migrations `000001`–`000005` (roles, tables, constraints, triggers including `trg_pc_guard`, RLS, views, seed price book, provider certifications, audit-outbox RLS);
  - the transaction runner and repositories;
  - RLS and constraint tests on Postgres 17 with testcontainers.

### Outstanding (not yet done)

- **Other teams** (tracked in [`docs/lld/billing-open-items.md`](docs/lld/billing-open-items.md)):
  - **IAM:** the operator path, OP-G2 / OP-G3. Until it is live, operator routes answer `403` outside dev/test.
  - **Signup BFF (BL-OQ-8):** promote to staging, the Pact contract, and the staging Test-Clock E2E. Billing must also provide the Pact broker details and its provider verification job.
  - **Usage & Metering:** the `UsagePeriodClosed` contract (BL-OQ-24).
  - **Notification:** Billing messages (BL-OQ-12).
  - **Platform-SRE:** Istio sidecar injection on `bff`, and the IaC topology.
- **Platform libraries:**
  - a Glue encode codec in platform-events, so Billing can drop its own;
  - span attribute, link and span-id helpers in platform-gincommon, so `adapters/observability` can drop OpenTelemetry;
  - `metricslint refs` checking unregistered gauges;
  - a header hook for `Retry-After`.
- **This repository:**
  - the price-book and I-11 display caches of LLD §6 (pricing reads Postgres and I-11 is called every time today);
  - integration tests, image build, Trivy, a coverage gate and the provider-certification release gate in CI (LLD §14.6);
  - merging the stacked `feat/billing-phase-*` branches to `main`;
  - the first deployment (§19.1) and the PCI owner group review for production.
