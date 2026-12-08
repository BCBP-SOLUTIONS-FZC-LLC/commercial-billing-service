#!/bin/bash
# =============================================================================
# init-keycloak.sh — Create the iam-realm-provisioner client in Keycloak master realm
#
# Run once after first `make docker-up` to enable RP-3/RP-4 (saga confirms).
#
# Prerequisites: Docker containers running (make docker-up)
# Usage: bash scripts/init-keycloak.sh
# =============================================================================

set -euo pipefail

KC_URL="http://localhost:8091"
ADMIN_USER="admin"
ADMIN_PASS="admin"
CLIENT_ID="iam-realm-provisioner"
CLIENT_SECRET="dev-secret-change-me"

G='\033[0;32m'; R='\033[0;31m'; Y='\033[1;33m'; N='\033[0m'
pass() { echo -e "  ${G}✅ $*${N}"; }
fail() { echo -e "  ${R}❌ $*${N}"; exit 1; }
info() { echo -e "  ${Y}→  $*${N}"; }

echo ""
echo "━━ Keycloak Init ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

# Wait for Keycloak to be ready
info "Waiting for Keycloak at $KC_URL ..."
for i in $(seq 1 30); do
  if curl -s -o /dev/null "$KC_URL/realms/master"; then
    pass "Keycloak is ready"
    break
  fi
  sleep 2
  if [[ $i -eq 30 ]]; then
    fail "Keycloak not ready after 60s — run: make docker-up"
  fi
done

# Get admin token
info "Getting admin token..."
TOKEN=$(curl -s -X POST "$KC_URL/realms/master/protocol/openid-connect/token" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "username=$ADMIN_USER&password=$ADMIN_PASS&grant_type=password&client_id=admin-cli" \
  | python3 -c "import sys,json; print(json.load(sys.stdin)['access_token'])" 2>/dev/null)

[[ -z "$TOKEN" ]] && fail "Failed to get admin token — check Keycloak is running"
pass "Got admin token"

# Check if client already exists
EXISTING=$(curl -s -H "Authorization: Bearer $TOKEN" \
  "$KC_URL/admin/realms/master/clients?clientId=$CLIENT_ID" \
  | python3 -c "import sys,json; d=json.load(sys.stdin); print(d[0]['id'] if d else '')" 2>/dev/null)

if [[ -n "$EXISTING" ]]; then
  pass "Client '$CLIENT_ID' already exists (id=$EXISTING) — skipping"
else
  # Create the iam-realm-provisioner client
  info "Creating client '$CLIENT_ID'..."
  HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
    -X POST "$KC_URL/admin/realms/master/clients" \
    -H "Authorization: Bearer $TOKEN" \
    -H "Content-Type: application/json" \
    -d "{
      \"clientId\": \"$CLIENT_ID\",
      \"secret\": \"$CLIENT_SECRET\",
      \"enabled\": true,
      \"serviceAccountsEnabled\": true,
      \"directAccessGrantsEnabled\": false,
      \"publicClient\": false,
      \"standardFlowEnabled\": false,
      \"protocol\": \"openid-connect\"
    }")
  [[ "$HTTP_CODE" == "201" ]] || fail "Failed to create client (HTTP $HTTP_CODE)"
  pass "Client '$CLIENT_ID' created"

  # Grant admin role to service account
  info "Granting realm-admin role to service account..."
  CLIENT_UUID=$(curl -s -H "Authorization: Bearer $TOKEN" \
    "$KC_URL/admin/realms/master/clients?clientId=$CLIENT_ID" \
    | python3 -c "import sys,json; print(json.load(sys.stdin)[0]['id'])" 2>/dev/null)

  SA_ID=$(curl -s -H "Authorization: Bearer $TOKEN" \
    "$KC_URL/admin/realms/master/clients/$CLIENT_UUID/service-account-user" \
    | python3 -c "import sys,json; print(json.load(sys.stdin)['id'])" 2>/dev/null)

  REALM_ADMIN_ROLE=$(curl -s -H "Authorization: Bearer $TOKEN" \
    "$KC_URL/admin/realms/master/roles/realm-admin" \
    | python3 -c "import sys,json; d=json.load(sys.stdin); print(d.get('id',''))" 2>/dev/null)

  curl -s -X POST "$KC_URL/admin/realms/master/users/$SA_ID/role-mappings/realm" \
    -H "Authorization: Bearer $TOKEN" \
    -H "Content-Type: application/json" \
    -d "[{\"id\":\"$REALM_ADMIN_ROLE\",\"name\":\"realm-admin\"}]" > /dev/null
  pass "realm-admin role granted"
fi

echo ""
echo -e "${G}╔═══════════════════════════════════════════════════╗${N}"
echo -e "${G}║  Keycloak init complete!                          ║${N}"
echo -e "${G}║  Realm Provisioner can now provision tenant realms ║${N}"
echo -e "${G}║  Restart billing server: make run                 ║${N}"
echo -e "${G}╚═══════════════════════════════════════════════════╝${N}"
echo ""
echo "  Keycloak UI: http://localhost:8091 (admin/admin)"
echo "  Client: $CLIENT_ID / secret: $CLIENT_SECRET"
