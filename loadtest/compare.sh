#!/usr/bin/env bash
# Runs the same load against edgegate three times: plain proxy, collapsing only, and
# Redis cache + collapsing. Prints one table. Needs the compose stack and k6.
set -euo pipefail
cd "$(dirname "$0")/.."
RATE=${RATE:-400} DURATION=${DURATION:-30s}
mkdir -p loadtest/results

upstream_calls() {
  curl -s localhost:9091/metrics | awk '/^edgegate_upstream_requests_total\{route="products"\}/ {print $2}' | cut -d. -f1
}

run() {
  local name=$1 cache=$2 collapse=$3
  CACHE_ENABLED=$cache COLLAPSE_ENABLED=$collapse ANON_BURST=1000000 ANON_PER_SECOND=1000000 \
    docker compose up -d --wait edgegate >/dev/null 2>&1
  docker compose exec -T redis sh -c "redis-cli --scan --pattern 'cache:*' | xargs -r redis-cli del" >/dev/null
  # warm up connections and the JVM, then measure
  RATE=50 DURATION=5s k6 run --quiet loadtest/catalog.js >/dev/null 2>&1 || true
  local before; before=$(upstream_calls); before=${before:-0}
  RATE=$RATE DURATION=$DURATION k6 run --quiet --summary-export "loadtest/results/$name.json" \
    loadtest/catalog.js >/dev/null 2>&1 || true
  local after; after=$(upstream_calls)
  jq -r --arg n "$name" --arg up "$((after - before))" '
    .metrics as $m |
    [$n,
     ($m.http_reqs.count | tostring),
     ($m.http_reqs.rate | floor | tostring),
     ($m.http_req_duration["p(50)"] | . * 100 | round / 100 | tostring),
     ($m.http_req_duration["p(95)"] | . * 100 | round / 100 | tostring),
     ($m.http_req_duration["p(99)"] | . * 100 | round / 100 | tostring),
     (($m.http_req_failed.value // $m.http_req_failed.rate // 0) * 100 | tostring) + "%",
     $up]
    | @tsv' "loadtest/results/$name.json"
}

{
  printf 'mode\trequests\treq/s\tp50 ms\tp95 ms\tp99 ms\terrors\tcalls to orderflow\n'
  run "plain proxy" false false
  run "collapse only" false true
  run "cache + collapse" true true
} | column -t -s $'\t' | tee loadtest/results/summary.txt

# leave the gateway in its normal configuration
docker compose up -d --wait edgegate >/dev/null 2>&1
