# Vendored producer schemas

Schemas of events **Billing consumes**, copied from the producing service, so the
contract tests check that what the producer sends passes Billing's own schema
(`internal/adapters/eventbus/schemas`) and decodes in Billing's consumer.
Refresh by re-vendoring from the commit below; never edit by hand.

| Directory (queue) | Source | Commit |
|---|---|---|
| `commercial-usage-metering/` (`usage-billing-q`) | `commercial-usage-metering-service` `api/asyncapi.yaml` `components.schemas.UsagePeriodClosedPayload` (Usage & Metering LLD rev 0.5 §7.2.4) | `d290a0a` (branch `feat/usage-metering-p3-p8`, phase P5; not yet on their `main`). Re-vendor from `main` once it merges |
