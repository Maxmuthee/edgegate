#!/usr/bin/env bash
# Takes every README screenshot against the running compose stack. Run from the repo root
# with an X display (Xvfb) in $DISPLAY. Output: docs/screenshots/*.png
set -euo pipefail
S=scripts/screenshots
OUT=docs/screenshots
mkdir -p "$OUT"
shot() { python3 $S/term.py "$OUT/$1.png" "$S/$1.cmds" --prompt-dir edgegate "${@:2}"; }

shot 02-smoke --cols 100 --rows 30
shot 03-edge-auth --cols 104 --rows 30 --setup $S/amina.sh
shot 04-cache --cols 104 --rows 34
shot 06-rate-limit --cols 104 --rows 28 --setup $S/amina.sh
shot 07-bff --cols 112 --rows 46 --setup $S/amina-order.sh

# Dashboard under mixed traffic. k6 sends from one IP, so lift the anonymous and login
# limits for this part; the per-user limit stays real, so the 429s shown are genuine.
ANON_BURST=100000 ANON_PER_SECOND=100000 LOGIN_BURST=50 LOGIN_PER_SECOND=50 \
  docker compose up -d --wait edgegate
# earlier shots drained this IP's buckets; start the demo traffic from full ones
docker compose exec -T redis sh -c "redis-cli --scan --pattern 'rl:*' | xargs -r redis-cli del" >/dev/null
docker compose restart prometheus
k6 run --quiet -e DURATION=3m loadtest/traffic.js > /tmp/traffic.log 2>&1 &
K6=$!
sleep 170
# the last 2 minutes: steady traffic, without the JVM warm-up spikes of the first seconds
python3 $S/page.py 'http://localhost:3000/d/edgegate/edgegate?orgId=1&from=now-2m&to=now&kiosk' \
  "$OUT/01-dashboard.png" 1600 1180 8000
wait $K6 || true

shot 05-load --cols 104 --rows 14 --timeout 1200
shot 09-tests --cols 100 --rows 30
