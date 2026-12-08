#!/bin/bash
# =============================================================================
# seed-master.sh — Master seed for manual testing (Sheet: 01_Subscription)
#
# Usage:  bash scripts/seed-master.sh
#
# Prerequisites:
#   make docker-up && make migrate && make run
#
# Strategy:
#   READ-ONLY test tenants  → B-O1 operator stub (fast, no IAM needed)
#   MUTATION test tenants   → Direct SQL via billing_system (bypasses provider
#                             restriction: operator_stub blocks tenant mutations)
#
# Safe to re-run (idempotent — uses fixed UUIDs + ON CONFLICT DO NOTHING)
# =============================================================================

set -euo pipefail

BASE="http://localhost:8180"
DB_SYS="postgresql://billing_system:devpassword@localhost:5634/billing"   # SELECT + BYPASSRLS (reads)
DB_APP="postgresql://billing_app:devpassword@localhost:5634/billing?sslmode=disable"   # INSERT/UPDATE (writes)
REASON="Seed data for 01_Subscription manual testing"

# ─── TENANT UUIDs (fixed, memorable) ─────────────────────────────────────────
# P1-* GET tests (read-only) — created via B-O1
TENANT_ACTIVE="aaaa0001-0001-0001-0001-000000000001"  # P1-01,07-10,17,18,20,22
TENANT_TRIAL="aaaa0002-0001-0001-0001-000000000002"   # P1-02 | P2-01..16
TENANT_PAST_DUE="aaaa0003-0001-0001-0001-000000000003" # P1-03  (SQL state)
TENANT_INFLIGHT="aaaa0004-0001-0001-0001-000000000004" # P1-04  (no sub = status:none)
TENANT_NO_SUB="aaaa0006-0001-0001-0001-000000000006"  # P1-06 | P12-04 | P13-03 | P24-02
TENANT_ENDED="aaaa0007-0001-0001-0001-000000000007"   # P1-11  (SQL state)
TENANT_PAUSED="aaaa0008-0001-0001-0001-000000000008"  # P1-12
TENANT_PLAN_CHANGE="aaaa0009-0001-0001-0001-000000000009" # P1-13
TENANT_SEAT_REDUCTION="aaaa0010-0001-0001-0001-000000000010" # P1-14

# P12/P13/P14 MUTATION tests — created via SQL (origin=trial_conversion)
TENANT_FOR_CANCEL="bbbb0001-0001-0001-0001-000000000001"  # P12-01 (cancel immediately)
TENANT_CANCEL_PERIOD="bbbb0002-0001-0001-0001-000000000002" # P12-02 | P13-01 (cancel at period end)
TENANT_CANCELLED="bbbb0003-0001-0001-0001-000000000003"   # P1-05 | P12-03 | P13-02 | P14-01
TENANT_FOR_RESUME="bbbb0004-0001-0001-0001-000000000004"  # P13-01 extra
TENANT_FOR_REACTIVATE="bbbb0005-0001-0001-0001-000000000005" # P14-01

# Users
USER_OWNER="cccc0001-0001-0001-0001-000000000001"
USER_OPERATOR="cccc0005-0001-0001-0001-000000000005"

# ─── Colours ─────────────────────────────────────────────────────────────────
G='\033[0;32m'; R='\033[0;31m'; Y='\033[1;33m'; B='\033[0;34m'; N='\033[0m'
pass()    { echo -e "  ${G}✅ $*${N}"; }
fail()    { echo -e "  ${R}❌ $*${N}"; exit 1; }
info()    { echo -e "  ${Y}→  $*${N}"; }
skip()    { echo -e "  ${Y}⚠️  SKIP: $*${N}"; }
section() { echo -e "\n${B}━━ $* ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${N}"; }

# ─── Helpers ─────────────────────────────────────────────────────────────────
check_health() {
  local code; code=$(curl -s -o /dev/null -w "%{http_code}" "$1/healthz")
  [[ "$code" == "200" ]] && pass "$2" || fail "$2 NOT healthy — run: make docker-up && make run"
}

# Create active subscription via B-O1 (operator stub — read-only tests only)
# Idempotent: skips if subscription already exists
stub_conversion() {
  local tenant=$1 plan=${2:-pro} interval=${3:-month} seats=${4:-25}

  # Check if subscription already exists
  local existing_status
  existing_status=$(curl -s "$BASE/api/v1/tenants/$tenant/subscription" \
    -H "x-user-id: $USER_OWNER" -H "x-tenant-id: $tenant" -H "x-tenant-roles: tenant_owner" \
    | python3 -c "import sys,json; print(json.load(sys.stdin).get('status',''))" 2>/dev/null || echo "")
  if [[ -n "$existing_status" && "$existing_status" != "none" ]]; then
    local existing_id
    existing_id=$(curl -s "$BASE/api/v1/tenants/$tenant/subscription" \
      -H "x-user-id: $USER_OWNER" -H "x-tenant-id: $tenant" -H "x-tenant-roles: tenant_owner" \
      | python3 -c "import sys,json; print(json.load(sys.stdin).get('billing_subscription_id',''))" 2>/dev/null || echo "")
    pass "Already exists (status=$existing_status) → $existing_id  [SKIP]"
    echo "$existing_id"
    return 0
  fi

  info "B-O1 stub conversion → tenant ${tenant:0:8}... (plan=$plan)"
  local resp code
  resp=$(curl -s -w "\n%{http_code}" -X POST "$BASE/api/v1/operator/tenants/$tenant/conversions" \
    -H "x-user-id: $USER_OPERATOR" \
    -H "x-tenant-id: 00000000-0000-0000-0000-000000000000" \
    -H "x-tenant-roles: platform_operator" \
    -H "Content-Type: application/json" \
    -H "Idempotency-Key: seed-b01-$tenant" \
    -d "{\"plan\":\"$plan\",\"interval\":\"$interval\",\"licensed_seats\":$seats,\"reason\":\"$REASON\"}")
  code=$(echo "$resp" | tail -1)
  [[ "$code" == "202" ]] || fail "B-O1 failed: HTTP $code — $(echo "$resp" | head -1)"
  local sub_id; sub_id=$(echo "$resp" | head -1 | python3 -c "import sys,json; print(json.load(sys.stdin).get('billing_subscription_id',''))" 2>/dev/null)
  pass "Created → $sub_id"
  echo "$sub_id"
}

# Wait for subscription to become active (saga completes via realm-provisioner)
wait_active() {
  local tenant=$1 waited=0 max=${2:-20}
  info "Waiting for saga → active (max ${max}s)..."
  while [[ $waited -lt $max ]]; do
    local status; status=$(curl -s "$BASE/api/v1/tenants/$tenant/subscription" \
      -H "x-user-id: $USER_OWNER" -H "x-tenant-id: $tenant" -H "x-tenant-roles: tenant_owner" \
      | python3 -c "import sys,json; print(json.load(sys.stdin).get('status',''))" 2>/dev/null)
    [[ "$status" == "active" ]] && { pass "Active ✓"; return 0; }
    sleep 2; waited=$((waited+2))
  done
  fail "Timeout waiting for active on $tenant"
}

# Get current record_version
get_rv() {
  curl -s "$BASE/api/v1/tenants/$1/subscription" \
    -H "x-user-id: $USER_OWNER" -H "x-tenant-id: $1" -H "x-tenant-roles: tenant_owner" \
    | python3 -c "import sys,json; print(json.load(sys.stdin).get('record_version',1))" 2>/dev/null || echo "1"
}

# Insert subscription directly via SQL (for mutation test tenants)
# Uses billing_system role (BYPASSRLS) + origin=trial_conversion
# so tenant routes (cancel/resume/reactivate) work correctly
# Idempotent: skips if subscription already exists
sql_insert_active_sub() {
  local tenant=$1 plan=${2:-pro} interval=${3:-month} seats=${4:-25}

  # Check if already exists
  local existing_status
  existing_status=$(psql "$DB_SYS" -t -c "SELECT status FROM subscriptions WHERE tenant_id='$tenant'::uuid LIMIT 1;" 2>/dev/null | tr -d ' \n')
  if [[ -n "$existing_status" ]]; then
    pass "Already exists (status=$existing_status)  [SKIP]"
    return 0
  fi

  info "SQL insert active sub → tenant ${tenant:0:8}... (origin=trial_conversion)"

  psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$tenant';

-- billing account (required before subscription)
INSERT INTO billing_accounts (tenant_id, provider, provider_customer_id, currency, iam_lifecycle)
VALUES ('$tenant'::uuid, 'manual', 'cus_seed_$tenant', 'USD', 'active')
ON CONFLICT (tenant_id) DO NOTHING;

-- subscription with trial_conversion origin (tenant can cancel/resume/reactivate)
INSERT INTO subscriptions (
  billing_subscription_id, tenant_id, provider, provider_subscription_id,
  origin, plan, interval, status,
  current_period_start, current_period_end, payment_confirmed_at,
  auto_renew, record_version
)
VALUES (
  gen_random_uuid(), '$tenant'::uuid, 'manual', 'sub_seed_$tenant',
  'trial_conversion', '$plan', '$interval', 'active',
  now(), now() + interval '30 days', now(),
  true, 1
)
ON CONFLICT DO NOTHING;

-- subscription_items (required: billing service needs this for licensed_seats + unit_price)
INSERT INTO subscription_items (tenant_id, billing_subscription_id, kind, price_id, quantity)
SELECT
  '$tenant'::uuid,
  billing_subscription_id,
  'seats',
  (SELECT price_id FROM plan_prices WHERE provider='manual' AND plan='$plan' AND interval='$interval' LIMIT 1),
  $seats
FROM subscriptions WHERE tenant_id='$tenant'::uuid
ON CONFLICT (billing_subscription_id, kind) DO NOTHING;

COMMIT;
SQL

  local status; status=$(curl -s "$BASE/api/v1/tenants/$tenant/subscription" \
    -H "x-user-id: $USER_OWNER" -H "x-tenant-id: $tenant" -H "x-tenant-roles: tenant_owner" \
    | python3 -c "import sys,json; print(json.load(sys.stdin).get('status',''))" 2>/dev/null)
  [[ "$status" == "active" ]] && pass "Active ✓ (origin=trial_conversion, tenant can cancel)" \
    || fail "Subscription not active after SQL insert — got: $status"
}

# Set subscription to cancelled via SQL (seed only — tests the state, not the transition)
# Idempotent: skips if already cancelled/ended
cancel_sub() {
  local tenant=$1 mode=${2:-immediate}
  local current_status
  current_status=$(psql "$DB_SYS" -t -c "SELECT status FROM subscriptions WHERE tenant_id='$tenant'::uuid LIMIT 1;" 2>/dev/null | tr -d ' \n')
  if [[ "$current_status" == "cancelled" || "$current_status" == "ended" ]]; then
    pass "Already $current_status  [SKIP]"
    return 0
  fi

  if [[ "$mode" == "period-end" ]]; then
    info "Setting cancel-at-period-end (auto_renew=false) via SQL..."
    psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$tenant';
UPDATE subscriptions SET auto_renew=false, cancelled_at=now(), cancel_reason='auto_renew_off'
WHERE tenant_id='$tenant'::uuid AND status='active';
COMMIT;
SQL
    pass "Cancelled at period end (status=active, auto_renew=false)"
  else
    info "Setting status=cancelled via SQL..."
    psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$tenant';
UPDATE subscriptions SET status='cancelled', cancelled_at=now(), cancel_reason='customer', auto_renew=false
WHERE tenant_id='$tenant'::uuid;
COMMIT;
SQL
    pass "Subscription cancelled immediately"
  fi
}

# =============================================================================
echo -e "\n${B}╔═══════════════════════════════════════════════════════════╗${N}"
echo -e "${B}║  BILLING SEED — 01_Subscription (71 cases)                ║${N}"
echo -e "${B}╚═══════════════════════════════════════════════════════════╝${N}"

# ─────────────────────────────────────────────────────────────────────────────
section "0 / HEALTH CHECK"
# ─────────────────────────────────────────────────────────────────────────────
check_health "http://localhost:8180" "Billing      :8180"
check_health "http://localhost:8083" "IAM Org-Mbr  :8083"
check_health "http://localhost:8081" "Realm-Prov   :8081"
check_health "http://localhost:8280" "Entitlements :8280"
check_health "http://localhost:8082" "Audit-log    :8082"

# ─────────────────────────────────────────────────────────────────────────────
section "1 / TENANT_ACTIVE  →  P1-01, P1-07–10, P1-17–18, P1-20, P1-22 | P2-05"
# Active, pro plan, 25 seats — read tests + auth header tests
# ─────────────────────────────────────────────────────────────────────────────
stub_conversion "$TENANT_ACTIVE" "pro" "month" 25
wait_active "$TENANT_ACTIVE"

# ─────────────────────────────────────────────────────────────────────────────
section "2 / TENANT_TRIAL   →  P1-02 | P2-01,02,03,04,06,07,08,09,10,11,12,13,14,15,16"
# Trial=true subscription (B-O1 always creates trial=true via operator_stub)
# This tenant is also used for ALL P2 checkout tests (trial→paid flow)
# ─────────────────────────────────────────────────────────────────────────────
stub_conversion "$TENANT_TRIAL" "starter" "month" 10
wait_active "$TENANT_TRIAL"

# ─────────────────────────────────────────────────────────────────────────────
section "3 / TENANT_PAST_DUE  →  P1-03"
# past_due requires a stripe webhook (invoice.payment_failed)
# Step 1: create active subscription
# Step 2: set past_due_since via SQL (stripe webhook would do this in real flow)
# ─────────────────────────────────────────────────────────────────────────────
CURRENT_PD=$(psql "$DB_SYS" -t -c "SELECT status FROM subscriptions WHERE tenant_id='$TENANT_PAST_DUE'::uuid LIMIT 1;" 2>/dev/null | tr -d ' \n')
if [[ "$CURRENT_PD" == "past_due" ]]; then
  pass "Already past_due  [SKIP]"
else
  stub_conversion "$TENANT_PAST_DUE" "pro" "month" 25
  wait_active "$TENANT_PAST_DUE"
  info "Setting past_due state via SQL (mimics invoice.payment_failed webhook)..."
  psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$TENANT_PAST_DUE';
UPDATE subscriptions SET status='past_due', past_due_since=now() - interval '3 days'
WHERE tenant_id='$TENANT_PAST_DUE'::uuid;
COMMIT;
SQL
  STATUS=$(curl -s "$BASE/api/v1/tenants/$TENANT_PAST_DUE/subscription" \
    -H "x-user-id: $USER_OWNER" -H "x-tenant-id: $TENANT_PAST_DUE" -H "x-tenant-roles: tenant_owner" \
    | python3 -c "import sys,json; d=json.load(sys.stdin); print(f\"{d.get('status')} past_due_since={d.get('past_due_since')}\")" 2>/dev/null)
  pass "Past due → $STATUS"
fi

# ─────────────────────────────────────────────────────────────────────────────
section "4 / TENANT_INFLIGHT  →  P1-04"
# In-flight = no subscription exists → GET returns status:none + actions:[start_subscription]
# No seed needed — fresh UUID
# ─────────────────────────────────────────────────────────────────────────────
info "No seed needed — fresh UUID $TENANT_INFLIGHT has no subscription"
pass "TENANT_INFLIGHT ready (GET will return status=none)"

# ─────────────────────────────────────────────────────────────────────────────
section "5 / TENANT_CANCELLED  →  P1-05 | P12-03 | P13-02 | P14-01"
# Immediately cancelled subscription (SQL insert + cancel)
# Uses origin=trial_conversion so tenant cancel route works
# ─────────────────────────────────────────────────────────────────────────────
sql_insert_active_sub "$TENANT_CANCELLED" "pro" "month" 25
cancel_sub "$TENANT_CANCELLED" "immediate"

# ─────────────────────────────────────────────────────────────────────────────
section "6 / TENANT_NO_SUB  →  P1-06 | P12-04 | P13-03 | P24-02"
# No subscription at all — GET returns 404 SUBSCRIPTION_NOT_FOUND
# No seed needed
# ─────────────────────────────────────────────────────────────────────────────
info "No seed needed — fresh UUID $TENANT_NO_SUB"
pass "TENANT_NO_SUB ready (GET will return 404)"

# ─────────────────────────────────────────────────────────────────────────────
section "7 / TENANT_ENDED  →  P1-11 | P12-10 | P14-06"
# Ended subscription (SQL: active → ended)
# ─────────────────────────────────────────────────────────────────────────────
CURRENT_EN=$(psql "$DB_SYS" -t -c "SELECT status FROM subscriptions WHERE tenant_id='$TENANT_ENDED'::uuid LIMIT 1;" 2>/dev/null | tr -d ' \n')
if [[ "$CURRENT_EN" == "ended" ]]; then
  pass "Already ended  [SKIP]"
else
  stub_conversion "$TENANT_ENDED" "starter" "month" 5
  wait_active "$TENANT_ENDED"
  info "Setting status=ended via SQL..."
  psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$TENANT_ENDED';
UPDATE subscriptions SET status='ended', ended_at=now() - interval '1 day', auto_renew=false
WHERE tenant_id='$TENANT_ENDED'::uuid;
COMMIT;
SQL
  pass "Subscription ended"
fi

# ─────────────────────────────────────────────────────────────────────────────
section "8 / TENANT_PAUSED  →  P1-12"
# Collection paused via B-O10 operator route
# ─────────────────────────────────────────────────────────────────────────────
stub_conversion "$TENANT_PAUSED" "pro" "month" 25
wait_active "$TENANT_PAUSED"
info "Pausing collection via B-O10..."
PAUSE_CODE=$(curl -s -o /dev/null -w "%{http_code}" -X PUT \
  "$BASE/api/v1/operator/tenants/$TENANT_PAUSED/collection-pause" \
  -H "x-user-id: $USER_OPERATOR" -H "x-tenant-id: 00000000-0000-0000-0000-000000000000" \
  -H "x-tenant-roles: platform_operator" -H "Content-Type: application/json" \
  -H "Idempotency-Key: seed-pause-$TENANT_PAUSED" \
  -d "{\"paused\":true,\"reason\":\"$REASON\"}")
[[ "$PAUSE_CODE" == "200" ]] && pass "Collection paused (collection_paused=true)" \
  || fail "B-O10 pause failed: HTTP $PAUSE_CODE"

# ─────────────────────────────────────────────────────────────────────────────
section "9 / TENANT_PLAN_CHANGE  →  P1-13"
# Active subscription with a pending downgrade (deferred to period end)
# ─────────────────────────────────────────────────────────────────────────────
stub_conversion "$TENANT_PLAN_CHANGE" "pro" "month" 25
wait_active "$TENANT_PLAN_CHANGE"
# Check if plan change already exists
PC_EXISTS=$(psql "$DB_SYS" -t -c "SELECT COUNT(*) FROM plan_change_requests WHERE tenant_id='$TENANT_PLAN_CHANGE'::uuid AND status='scheduled';" 2>/dev/null | tr -d ' \n')
if [[ "$PC_EXISTS" -gt "0" ]]; then
  pass "Plan change already scheduled  [SKIP]"
else
  info "Inserting pending downgrade pro→starter via SQL..."
  SUB_ID=$(psql "$DB_SYS" -t -c "SELECT billing_subscription_id FROM subscriptions WHERE tenant_id='$TENANT_PLAN_CHANGE'::uuid LIMIT 1;" 2>/dev/null | tr -d ' \n')
  psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$TENANT_PLAN_CHANGE';
INSERT INTO plan_change_requests (change_id, tenant_id, billing_subscription_id,
  from_plan, to_plan, direction, status, effective_at, requested_by, idempotency_key)
VALUES (gen_random_uuid(), '$TENANT_PLAN_CHANGE'::uuid, '$SUB_ID'::uuid,
  'pro', 'starter', 'downgrade', 'scheduled',
  now() + interval '30 days',
  '$USER_OWNER'::uuid, 'seed-planchange-$TENANT_PLAN_CHANGE')
ON CONFLICT DO NOTHING;
COMMIT;
SQL
  pass "Pending downgrade scheduled (pending_plan_change will be populated in GET)"
fi

# ─────────────────────────────────────────────────────────────────────────────
section "10 / TENANT_SEAT_REDUCTION  →  P1-14"
# Scheduled seat reduction via B-P10
# ─────────────────────────────────────────────────────────────────────────────
stub_conversion "$TENANT_SEAT_REDUCTION" "pro" "month" 25
wait_active "$TENANT_SEAT_REDUCTION"
SR_EXISTS=$(psql "$DB_SYS" -t -c "SELECT COUNT(*) FROM seat_change_schedules WHERE tenant_id='$TENANT_SEAT_REDUCTION'::uuid;" 2>/dev/null | tr -d ' \n')
if [[ "$SR_EXISTS" -gt "0" ]]; then
  pass "Seat reduction already scheduled  [SKIP]"
else
  info "Inserting seat reduction schedule via SQL..."
  SR_SUB_ID=$(psql "$DB_SYS" -t -c "SELECT billing_subscription_id FROM subscriptions WHERE tenant_id='$TENANT_SEAT_REDUCTION'::uuid LIMIT 1;" 2>/dev/null | tr -d ' \n')
  psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$TENANT_SEAT_REDUCTION';
INSERT INTO seat_change_schedules (schedule_id, tenant_id, billing_subscription_id,
  target_seats, effective_at, requested_by)
VALUES (gen_random_uuid(), '$TENANT_SEAT_REDUCTION'::uuid, '$SR_SUB_ID'::uuid,
  10, now() + interval '30 days', '$USER_OWNER'::uuid)
ON CONFLICT DO NOTHING;
COMMIT;
SQL
  pass "Seat reduction scheduled (scheduled_reduction will be populated in GET)"
fi

# ─────────────────────────────────────────────────────────────────────────────
section "11 / TENANT_FOR_CANCEL  →  P12-01 (cancel immediately)"
# Fresh active subscription that tenant CAN cancel (origin=trial_conversion)
# ─────────────────────────────────────────────────────────────────────────────
sql_insert_active_sub "$TENANT_FOR_CANCEL" "pro" "month" 25

# ─────────────────────────────────────────────────────────────────────────────
section "12 / TENANT_CANCEL_PERIOD  →  P12-02 (cancel at period end) | P13-01 (resume)"
# Active subscription → cancel at period end → auto_renew=false, status=active
# Then resume test (P13-01) can call resume on same tenant to restore auto_renew=true
# ─────────────────────────────────────────────────────────────────────────────
sql_insert_active_sub "$TENANT_CANCEL_PERIOD" "pro" "month" 25
cancel_sub "$TENANT_CANCEL_PERIOD" "period-end"

# ─────────────────────────────────────────────────────────────────────────────
section "13 / TENANT_FOR_REACTIVATE  →  P14-01 (reactivate cancelled)"
# Cancelled subscription that can be reactivated by tenant
# ─────────────────────────────────────────────────────────────────────────────
sql_insert_active_sub "$TENANT_FOR_REACTIVATE" "pro" "month" 25
cancel_sub "$TENANT_FOR_REACTIVATE" "for-reactivate"

# =============================================================================
# SUMMARY
# =============================================================================
echo ""
# ── Repair: ensure ALL subscriptions have subscription_items ─────────────────
# Catches any tenant seeded in an older run without items
section "REPAIR — subscription_items integrity check"
psql "$DB_APP" -q <<'SQL'
BEGIN;
-- Insert missing seat items for any subscription that has none
INSERT INTO subscription_items (tenant_id, billing_subscription_id, kind, price_id, quantity)
SELECT s.tenant_id, s.billing_subscription_id, 'seats',
       (SELECT price_id FROM plan_prices
        WHERE provider='manual' AND plan=s.plan AND interval=s.interval LIMIT 1),
       COALESCE((
         SELECT quantity FROM subscription_items
         WHERE billing_subscription_id=s.billing_subscription_id LIMIT 1), 25)
FROM subscriptions s
WHERE NOT EXISTS (
  SELECT 1 FROM subscription_items si
  WHERE si.billing_subscription_id = s.billing_subscription_id
)
AND s.provider = 'manual';
COMMIT;
SQL
pass "subscription_items repair complete"

# ── Repair: fix iam_lifecycle for paid tenants ────────────────────────────
# B-O1 (operator stub) always creates billing_accounts with iam_lifecycle='trial'.
# In production IAM updates this to 'active' after payment. Patch it here so
# token-addon eligibility (BIL-ADD-1) works correctly for paid test tenants.
section "REPAIR — iam_lifecycle: set active for paid tenants"
DB_PG="postgresql://postgres:devpassword@localhost:5634/billing"
psql "$DB_PG" -q <<SQL
BEGIN;
UPDATE billing_accounts
SET iam_lifecycle = 'active'
WHERE tenant_id IN (
  '$TENANT_ACTIVE',
  '$TENANT_PAST_DUE',
  '$TENANT_PAUSED',
  '$TENANT_PLAN_CHANGE',
  '$TENANT_SEAT_REDUCTION'
);
COMMIT;
SQL
pass "iam_lifecycle repair complete (paid tenants set to active)"

# ── Seed Entitlements DB with token quota for paid test tenants ──────────────
# B-P19 (token pack catalog) calls Entitlements for quota. Without this seed,
# ENTITLEMENTS_SERVICE_TOKEN bypasses mTLS but Entitlements still returns no
# quota → eligible=false reason=not_available. Seed the snapshot so paid tenants
# get eligible=true and can purchase token addons.
section "ENTITLEMENTS — seed token quota snapshots"
DB_ENT="postgresql://postgres:devpassword@localhost:5634/commercial_entitlements"
psql "$DB_ENT" -q <<SQL 2>/dev/null || info "Entitlements DB not reachable — skip quota seed"
INSERT INTO entitlement_snapshots
  (tenant_id, version, source_record_version, plan, state, feature_flags, model_tier, limits, cause)
VALUES
  ('$TENANT_ACTIVE',         1, 1, 'pro',        'active', '["token_addons"]', 'standard', '{"llm_token_quota_monthly":{"value":1000000}}', 'manual_recompute'),
  ('$TENANT_PAST_DUE',       1, 1, 'pro',        'active', '["token_addons"]', 'standard', '{"llm_token_quota_monthly":{"value":1000000}}', 'manual_recompute'),
  ('$TENANT_PAUSED',         1, 1, 'pro',        'active', '["token_addons"]', 'standard', '{"llm_token_quota_monthly":{"value":1000000}}', 'manual_recompute'),
  ('$TENANT_PLAN_CHANGE',    1, 1, 'pro',        'active', '["token_addons"]', 'standard', '{"llm_token_quota_monthly":{"value":1000000}}', 'manual_recompute'),
  ('$TENANT_SEAT_REDUCTION', 1, 1, 'pro',        'active', '["token_addons"]', 'standard', '{"llm_token_quota_monthly":{"value":1000000}}', 'manual_recompute'),
  ('$TENANT_TRIAL',          1, 1, 'starter',    'trial',  '["token_addons"]', 'standard', '{"llm_token_quota_monthly":{"value":100000}}',  'manual_recompute')
ON CONFLICT (tenant_id) DO UPDATE SET
  limits = EXCLUDED.limits,
  feature_flags = EXCLUDED.feature_flags,
  computed_at = now();
SQL
pass "Entitlements quota snapshots seeded (or skipped if DB not reachable)"

# ── Seed Stripe plan prices + token packs (direct SQL — bypasses OPERATOR_PATH_LIVE) ───────
# Required for B-P19 token pack catalog and B-P20 addon purchases on Stripe tenants.
section "STRIPE — plan prices + token packs"
psql "$DB_APP" -q <<SQL
BEGIN;
-- Stripe plan prices (stripe-mock returns amount=2000 for all; use that value)
INSERT INTO plan_prices (plan, interval, currency, unit_amount_minor, provider, provider_price_id, effective_from, created_by, reason)
VALUES
  ('pro',    'month', 'USD', 2000,  'stripe', 'price_pro_month',     now(), 'cccc0005-0001-0001-0001-000000000005', 'Local test'),
  ('pro',    'year',  'USD', 20000, 'stripe', 'price_pro_year',      now(), 'cccc0005-0001-0001-0001-000000000005', 'Local test'),
  ('starter','month', 'USD', 1000,  'stripe', 'price_starter_month', now(), 'cccc0005-0001-0001-0001-000000000005', 'Local test'),
  ('starter','year',  'USD', 10000, 'stripe', 'price_starter_year',  now(), 'cccc0005-0001-0001-0001-000000000005', 'Local test')
ON CONFLICT DO NOTHING;

-- Manual token pack
INSERT INTO token_packs (pack_code, resource, tokens, currency, amount_minor, provider, provider_price_id, active, effective_from, created_by, reason)
VALUES ('tokens_100k','llm_tokens',100000,'USD',999, 'manual',NULL,true,'2026-01-01T00:00:00Z','cccc0005-0001-0001-0001-000000000005','Local test')
ON CONFLICT DO NOTHING;

-- Stripe token pack (amount=2000 matches stripe-mock)
INSERT INTO token_packs (pack_code, resource, tokens, currency, amount_minor, provider, provider_price_id, active, effective_from, created_by, reason)
VALUES ('tokens_100k','llm_tokens',100000,'USD',2000,'stripe','price_tokens_100k',true,'2026-06-01T00:00:00Z','cccc0005-0001-0001-0001-000000000005','Local test Stripe')
ON CONFLICT DO NOTHING;

COMMIT;
SQL
pass "Stripe plan prices and token packs seeded"

# ── Seed eeee0003 Stripe tenant (for event testing) ──────────────────────────────────────────
# eeee0003 is a Stripe pro tenant used for B-P7, B-P20, B-P12 event testing.
# Not created by B-O1 (which uses manual provider). Must be seeded manually.
TENANT_STRIPE_PRO="eeee0003-0003-0003-0003-000000000003"
section "STRIPE TENANT — eeee0003 (Stripe pro, event testing)"
psql "$DB_APP" -q <<SQL
BEGIN;
SET LOCAL app.tenant_id = '$TENANT_STRIPE_PRO';

INSERT INTO billing_accounts (tenant_id, provider, provider_customer_id, currency, iam_lifecycle)
VALUES ('$TENANT_STRIPE_PRO','stripe','cus_eeee0003_test','USD','active')
ON CONFLICT (tenant_id) DO UPDATE SET iam_lifecycle='active', provider_customer_id='cus_eeee0003_test';

INSERT INTO subscriptions (
  billing_subscription_id, tenant_id, provider, provider_subscription_id,
  origin, plan, interval, status, current_period_start, current_period_end,
  payment_confirmed_at, auto_renew, record_version
) VALUES (
  gen_random_uuid(), '$TENANT_STRIPE_PRO',
  'stripe', 'sub_eeee0003_test',
  'trial_conversion', 'pro', 'month', 'active',
  now(), now() + interval '30 days', now(), true, 1
) ON CONFLICT DO NOTHING;

INSERT INTO subscription_items (tenant_id, billing_subscription_id, kind, price_id, quantity)
SELECT '$TENANT_STRIPE_PRO', billing_subscription_id, 'seats',
       (SELECT price_id FROM plan_prices WHERE provider='stripe' AND plan='pro' AND interval='month' LIMIT 1), 25
FROM subscriptions WHERE tenant_id='$TENANT_STRIPE_PRO' LIMIT 1
ON CONFLICT DO NOTHING;

COMMIT;
SQL
pass "eeee0003 Stripe tenant seeded"

# ── Seed Stripe certification (required for Stripe operations) ────────────────────────────────
section "STRIPE — provider certification"
psql "$DB_PG" -q <<SQL 2>/dev/null
INSERT INTO provider_certifications
  (provider, adapter_version, provider_api_version, suite_version, status,
   proration_mode, capabilities, results, certified_by, reviewed_by, review_reason, certified_at, reviewed_at)
VALUES (
  'stripe', '1.1.0+stripeapi.2026-11-18.endive', '2026-11-18.endive', 'cert-1.1',
  'passed', 'fallback',
  '{"checkout":true,"seat_purchase":true,"webhooks":true,"hosted_session":true,"Proration":"fallback"}',
  '[]',
  'cccc0005-0001-0001-0001-000000000005',
  'cccc0002-0001-0001-0001-000000000002',
  'Manual certification for local testing environment',
  now(), now()
) ON CONFLICT DO NOTHING;
SQL
pass "Stripe certification seeded (or already exists)"

# ── Seed RP tenant_realms for all test tenants (required for saga/Keycloak flow) ─────────────
section "REALM PROVISIONER — seed tenant_realms"
DB_PROV="postgresql://postgres:devpassword@localhost:5634/provisioner"
psql "$DB_PROV" -q <<SQL 2>/dev/null || info "RP DB not reachable — skip tenant_realms seed"
INSERT INTO tenant_realms (tenant_id, realm_name, strategy, keycloak_shard, status, converted_at, tenant_slug)
VALUES
  ('$TENANT_ACTIVE',         'trial','shared','shard-0','active',now(),'test-active'),
  ('$TENANT_TRIAL',          'trial','shared','shard-0','active',now(),'test-trial'),
  ('$TENANT_PAST_DUE',       'trial','shared','shard-0','active',now(),'test-pastdue'),
  ('$TENANT_PAUSED',         'trial','shared','shard-0','active',now(),'test-paused'),
  ('$TENANT_PLAN_CHANGE',    'trial','shared','shard-0','active',now(),'test-planchange'),
  ('$TENANT_SEAT_REDUCTION', 'trial','shared','shard-0','active',now(),'test-seatred'),
  ('$TENANT_NO_SUB',         'trial','shared','shard-0','active',now(),'test-nosub'),
  ('$TENANT_ENDED',          'trial','shared','shard-0','active',now(),'test-ended'),
  ('$TENANT_CANCELLED',      'trial','shared','shard-0','active',now(),'test-cancelled'),
  ('bbbb0001-0001-0001-0001-000000000001','trial','shared','shard-0','active',now(),'test-bbbb1'),
  ('bbbb0002-0001-0001-0001-000000000002','trial','shared','shard-0','active',now(),'test-bbbb2'),
  ('bbbb0003-0001-0001-0001-000000000003','trial','shared','shard-0','active',now(),'test-bbbb3'),
  ('bbbb0004-0001-0001-0001-000000000004','trial','shared','shard-0','active',now(),'test-bbbb4'),
  ('bbbb0005-0001-0001-0001-000000000005','trial','shared','shard-0','active',now(),'test-bbbb5'),
  ('$TENANT_STRIPE_PRO',     'trial','shared','shard-0','active',now(),'test-stripe-pro')
ON CONFLICT (tenant_id) DO UPDATE SET converted_at=now();
SQL
pass "tenant_realms seeded (or skipped if RP DB not reachable)"

echo -e "${G}╔═════════════════════════════════════════════════════════════════════╗${N}"
echo -e "${G}║   SEED COMPLETE — Paste these into your Postman environment         ║${N}"
echo -e "${G}╚═════════════════════════════════════════════════════════════════════╝${N}"
echo ""
echo "  BASE_URL = http://localhost:8180"
echo "  SWAGGER  = http://localhost:8180/docs/swagger/index.html"
echo ""
echo "  ── USERS ─────────────────────────────────────────────────────────────"
echo "  USER_OWNER    = $USER_OWNER    (x-tenant-roles: tenant_owner)"
echo "  USER_OPERATOR = $USER_OPERATOR (x-tenant-roles: platform_operator)"
echo "  USER_ADMIN    = cccc0002-0001-0001-0001-000000000002 (x-tenant-roles: tenant_admin)"
echo "  USER_MEMBER   = cccc0003-0001-0001-0001-000000000003 (x-tenant-roles: member)"
echo "  USER_TENDER   = cccc0004-0001-0001-0001-000000000004 (x-tenant-roles: tender_admin)"
echo ""
echo "  ── TENANT STATES for P1-* (GET /subscription) ────────────────────────"
printf "  %-24s = %s\n" "TENANT_ACTIVE"         "$TENANT_ACTIVE  → P1-01,07-10,17,18,20,22"
printf "  %-24s = %s\n" "TENANT_TRIAL"          "$TENANT_TRIAL   → P1-02 | P2-* all"
printf "  %-24s = %s\n" "TENANT_PAST_DUE"       "$TENANT_PAST_DUE → P1-03"
printf "  %-24s = %s\n" "TENANT_INFLIGHT"       "$TENANT_INFLIGHT → P1-04 (no sub)"
printf "  %-24s = %s\n" "TENANT_CANCELLED(B-O1)" "$TENANT_CANCELLED → P1-05"
printf "  %-24s = %s\n" "TENANT_NO_SUB"         "$TENANT_NO_SUB  → P1-06"
printf "  %-24s = %s\n" "TENANT_ENDED"          "$TENANT_ENDED   → P1-11"
printf "  %-24s = %s\n" "TENANT_PAUSED"         "$TENANT_PAUSED  → P1-12"
printf "  %-24s = %s\n" "TENANT_PLAN_CHANGE"    "$TENANT_PLAN_CHANGE → P1-13"
printf "  %-24s = %s\n" "TENANT_SEAT_REDUCTION" "$TENANT_SEAT_REDUCTION → P1-14"
echo ""
echo "  ── TENANT STATES for P12-* (POST /cancel) ────────────────────────────"
printf "  %-24s = %s\n" "TENANT_FOR_CANCEL"     "$TENANT_FOR_CANCEL → P12-01 (active, can cancel)"
printf "  %-24s = %s\n" "TENANT_CANCEL_PERIOD"  "$TENANT_CANCEL_PERIOD → P12-02 (at period end)"
printf "  %-24s = %s\n" "TENANT_CANCELLED(SQL)" "$TENANT_CANCELLED → P12-03 (already cancelled)"
printf "  %-24s = %s\n" "TENANT_NO_SUB"         "$TENANT_NO_SUB  → P12-04 (no subscription)"
printf "  %-24s = %s\n" "TENANT_ACTIVE"         "$TENANT_ACTIVE  → P12-05,06,09 (auth tests)"
printf "  %-24s = %s\n" "TENANT_ENDED"          "$TENANT_ENDED   → P12-10 (ended=not active)"
echo ""
echo "  ── TENANT STATES for P13-* (POST /resume) ────────────────────────────"
printf "  %-24s = %s\n" "TENANT_CANCEL_PERIOD"  "$TENANT_CANCEL_PERIOD → P13-01 (pending cancel → resume)"
printf "  %-24s = %s\n" "TENANT_CANCELLED"      "$TENANT_CANCELLED → P13-02 (already cancelled)"
printf "  %-24s = %s\n" "TENANT_NO_SUB"         "$TENANT_NO_SUB  → P13-03 (no subscription)"
echo ""
echo "  ── TENANT STATES for P14-* (POST /reactivate) ────────────────────────"
printf "  %-24s = %s\n" "TENANT_FOR_REACTIVATE" "$TENANT_FOR_REACTIVATE → P14-01 (cancelled sub)"
printf "  %-24s = %s\n" "TENANT_ACTIVE"         "$TENANT_ACTIVE  → P14-02 (already active = 409)"
echo ""
echo "  ── TENANT STATES for P24-* (GET /history) ────────────────────────────"
printf "  %-24s = %s\n" "TENANT_ACTIVE"         "$TENANT_ACTIVE  → P24-01,03,05 (has history)"
printf "  %-24s = %s\n" "TENANT_NO_SUB"         "$TENANT_NO_SUB  → P24-02 (empty history)"
echo ""
echo -e "  ${Y}⚠️  P1-15 (open purchases) and P1-16 (scheduled price):${N}"
echo "     Run manually in Swagger after seed — needs B-P7 seat purchase"
echo "     and B-O11 price update respectively."
echo ""
