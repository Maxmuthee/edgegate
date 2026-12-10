#!/usr/bin/env bash
# Checks the gateway end to end: caching, edge auth, an order paid through Kafka, rate limiting.
set -euo pipefail
GW=${GATEWAY_URL:-http://localhost:8080}
ok()   { printf '  \033[32m✓\033[0m %s\n' "$*"; }
fail() { printf '  \033[31m✗ %s\033[0m\n' "$*"; exit 1; }

echo "edgegate smoke test against $GW"

curl -sf "$GW/api/products?page=0&size=3&smoke=$RANDOM" >/dev/null || fail "catalog unreachable"
URL="$GW/api/products?page=0&size=3&t=$(date +%s%N)"
first=$(curl -s -D - -o /dev/null "$URL" | tr -d '\r' | awk 'tolower($1)=="x-cache:" {print $2}')
second=$(curl -s -D - -o /dev/null "$URL" | tr -d '\r' | awk 'tolower($1)=="x-cache:" {print $2}')
[ "$first" = MISS ] && [ "$second" = HIT ] && ok "catalog cached at the edge ($first then $second)" \
  || fail "expected MISS then HIT, got $first then $second"

code=$(curl -s -o /dev/null -w '%{http_code}' "$GW/api/orders")
[ "$code" = 401 ] && ok "no token -> 401 at the gateway" || fail "expected 401, got $code"

EMAIL="smoke.$(date +%s%N)@example.co.ke"
curl -sf "$GW/api/auth/register" -H 'Content-Type: application/json' \
  -d "{\"email\":\"$EMAIL\",\"password\":\"Smoke-test-123\",\"fullName\":\"Smoke Test\"}" >/dev/null
TOKEN=$(curl -sf "$GW/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"email\":\"$EMAIL\",\"password\":\"Smoke-test-123\"}" | jq -r .accessToken)
[ -n "$TOKEN" ] && [ "$TOKEN" != null ] && ok "registered and logged in through the gateway" || fail "login failed"

TEA=$(curl -sf "$GW/api/products?size=20" | jq -r '.content[] | select(.sku=="TEA-KTDA-1KG") | .id')
ORDER=$(curl -sf "$GW/api/orders" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"items\":[{\"productId\":\"$TEA\",\"quantity\":1}]}" | jq -r .id)
for _ in $(seq 1 60); do
  status=$(curl -sf "$GW/api/orders/$ORDER" -H "Authorization: Bearer $TOKEN" | jq -r .status)
  [ "$status" = PAID ] && break
  sleep 0.5
done
[ "$status" = PAID ] && ok "order placed and paid via Kafka" || fail "order stuck in $status"

for _ in $(seq 1 60); do
  receipt=$(curl -s "$GW/api/receipts/$ORDER" -H "Authorization: Bearer $TOKEN" | jq -r '.number // empty')
  [ -n "$receipt" ] && break
  sleep 0.5
done
[ -n "$receipt" ] && ok "receipt $receipt issued by the .NET service" || fail "no receipt for order $ORDER"

# 150 requests, 50 at a time: far faster than the 20/s refill, so the 60-token bucket runs dry
codes=$(seq 1 150 | xargs -P 50 -I{} curl -s -o /dev/null -w '%{http_code}\n' "$GW/api/orders?limit=1" \
  -H "Authorization: Bearer $TOKEN" | sort | uniq -c | awk '{printf "%s x %s  ", $1, $2}')
echo "$codes" | grep -q 429 && ok "burst of 150 -> rate limited ($codes)" || fail "no 429 in a burst: $codes"

echo "all checks passed"
