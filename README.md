# edgegate

An API gateway in Go: the one front door to an online shop's backend
([orderflow](https://github.com/Maxmuthee/orderflow)). It checks sign-in tokens before anything reaches a service,
limits how fast each customer can call, caches the public catalog in Redis, collapses identical requests into one,
and reports all of it to Prometheus and Grafana. A small NestJS layer on top gives a storefront one call per screen.

![Grafana dashboard for edgegate under mixed traffic: request rate, latency, cache hit ratio, upstream calls saved, 429s](docs/screenshots/01-dashboard.png)

## A shop's front door

The screenshots follow one customer, **Amina Wanjiru**, through the gateway, then a flash sale and a deploy to
Kubernetes. A GitHub Actions workflow ([`screenshots.yml`](.github/workflows/screenshots.yml)) takes them: it starts
the whole stack on a fresh runner and runs each command in a real terminal. The dashboard above was filmed while
[`loadtest/traffic.js`](loadtest/traffic.js) played shoppers browsing, signed-in customers checking orders and
anonymous clients probing private routes.

### 1. Start everything

One `docker compose up` builds orderflow straight from its GitHub repo and starts it with the gateway, the NestJS
layer, Prometheus and Grafana. Only the gateway is published: the services behind it can't be reached directly.
`./scripts/smoke.sh` checks the main paths through it.

![docker compose ps with eleven services, then the smoke test: six checks pass](docs/screenshots/02-smoke.png)

### 2. No token, no entry

The gateway verifies every token itself, with orderflow's public key (fetched from its JWKS endpoint and refreshed
when the key changes): signature (RS256 only), issuer and expiry. A request without a valid token stops at the
gateway with `401` and never costs a service anything. Amina's token gets her to her orders, but not to admin
routes, where the gateway answers `403` early.

![401 without a token, 200 for Amina's orders, 403 on an admin route](docs/screenshots/03-edge-auth.png)

### 3. Her catalog comes out of Redis

The catalog is public and the same for everyone, so the gateway keeps each page in Redis for 10 seconds. The
second request is answered without touching orderflow (`X-Cache: HIT`). Only `200` responses are stored, and
never anything the service marks `no-store` or `private`, so orders and profiles are never cached.

![MISS then HIT, the cached entry in Redis, and its TTL](docs/screenshots/04-cache.png)

### 4. A flash sale: 1,000 requests a second

[`loadtest/compare.sh`](loadtest/compare.sh) sends the same k6 load (1,000 catalog requests a second for 30
seconds) three times: through a plain proxy, with request collapsing only, and with the Redis cache plus
collapsing. The last column counts the calls that actually reached orderflow.

![k6 results for the three modes: latency percentiles and calls to orderflow](docs/screenshots/05-load.png)

With the cache on, 30,001 requests reached orderflow only **9 times** (each page once every 10 seconds), and p99
fell from **210 ms** to **1.3 ms**. Collapsing on its own saved few calls here (about 3.5%), because orderflow answers
the catalog in about a millisecond, so identical requests rarely overlap; the tail still dropped in this run (p99
3.9 ms). Collapsing pays off when the backend is slow: in the Go tests, 50 identical requests to a backend that
takes 200 ms reach it **once**. The plain proxy's tail moves between runs (p99 60 ms and 210 ms in two runs on the
same kind of runner); the cached path stayed near 1.3 ms in both.

### 5. Too many requests

Each signed-in customer has a token bucket of 60 requests that refills at 20 a second; anonymous clients get one
per IP, and logins a strict one per IP. The bucket lives in Redis and is updated by one Lua script, so the check
is atomic and every gateway replica shares the same count. A burst of 150 gets through until the bucket is
empty, then `429` with `Retry-After`.

![150 concurrent requests: some 200, the rest 429; then the 429 response headers](docs/screenshots/06-rate-limit.png)

### 6. One call per screen (NestJS)

A phone on a slow network pays for every round trip. The BFF (backend for frontend, in [`bff/`](bff)) builds each
screen in one call: it asks orderflow for the order, its payment, its receipt and its messages at the same time,
through the gateway, and returns exactly what the order page shows. That one call reaches three services in two
languages (the receipt comes from orderflow's C# service).

![The storefront call and the order page call, merged from three services](docs/screenshots/07-bff.png)

### 7. On Kubernetes

[`k8s/`](k8s) runs the gateway as two replicas (sharing one Redis, so the rate limit holds across both) with
health probes, a disruption budget and an autoscaler, plus orderflow (all four services) and its databases. CI deploys it to a real
kind cluster on every push and runs the smoke test through it.

![kubectl: deployments ready, two edgegate pods, HPA and PDB, then the smoke test passing](docs/screenshots/08-kind.png)

## How it's built

```
             ┌───────────────────────────── edgegate (Go) ─────────────────────────────┐
 client ───► │ route ─► verify JWT ─► rate limit ─► cache? ─► collapse ─► reverse proxy │ ───► orderflow
             │ (prefix)  (JWKS)      (Redis Lua)   (Redis)  (singleflight)  (keep-alive)│      auth · orders · payments · receipts
             └──────────────────────────────┬──────────────────────────────────────────┘
 NestJS BFF ─► edgegate                     └── /metrics (:9091) ─► Prometheus ─► Grafana
```

| Part | Where | Notes |
|---|---|---|
| Routing and proxy | `internal/proxy`, `internal/gateway` | Longest prefix wins. `X-Forwarded-For` is replaced, not appended, so clients can't spoof their IP. |
| Token checks | `internal/auth` | `golang-jwt` with keys from JWKS (`keyfunc`); unknown key ids trigger a refetch. |
| Rate limiting | `internal/ratelimit` | Token bucket as a Redis Lua script using Redis's clock. Fails open if Redis is down. |
| Cache and collapsing | `internal/cache`, `internal/gateway/cached.go` | JSON entries in Redis; `singleflight` per URL; the shared fetch is detached from the first caller's context. |
| Metrics | `internal/metrics` | Requests, latency histogram, upstream calls, cache results, collapsed requests, 429s. |
| BFF | `bff/` | NestJS 12, TypeScript, tested with `node:test` against a fake gateway. |

## Run it

Needs Docker; Go 1.26 and Node 24 for working on the code; k6 for the load tests.

```bash
docker compose up -d --build --wait   # orderflow, gateway (:8080), BFF (:4000), Prometheus (:9090), Grafana (:3000)
./scripts/smoke.sh                    # six checks through the gateway
./loadtest/compare.sh                 # the three-mode comparison (RATE=1000 DURATION=30s)
```

On kind:

```bash
kind create cluster --name edgegate --config k8s/kind.yaml
docker build -t edgegate:dev .                       # plus orderflow's four images, tagged orderflow/<service>:dev
kind load docker-image edgegate:dev --name edgegate  # and the orderflow images
kubectl apply -k k8s
```

Settings are environment variables: upstream URLs, `REDIS_ADDR`, `CACHE_TTL`, `CACHE_ENABLED`,
`COLLAPSE_ENABLED`, and bucket sizes (`USER_BURST`, `USER_PER_SECOND`, `ANON_*`, `LOGIN_*`). See
[`internal/config`](internal/config/config.go).

## How I checked it works

- **Go, 5 packages (`go test -race`):** route matching; forwarding and a dead upstream (`502`); a spoofed
  `X-Forwarded-For` that must not survive; tokens that are expired, forged, from the wrong issuer, without expiry or
  with `alg: none`, all refused; customers kept off admin routes; the token bucket emptying and refilling at
  exactly the right rate (with a fake Redis clock), separate buckets per user and per IP, failing open; cache hits,
  misses, errors never cached, private routes never cached; and 50 concurrent identical requests reaching the
  backend **once** with collapsing on, 50 times with it off.
- **NestJS, 6 tests:** screens built from canned gateway answers, the token passed through, a `404` from payments
  shown as "pending", `401` passed through, bad ids refused before any call.
- **End to end:** `smoke.sh` against Docker Compose and against kind in CI.

![go test -race and the BFF tests passing](docs/screenshots/09-tests.png)

### Bugs the checks caught

- **Nothing was ever cached.** The first live test showed `X-Cache: MISS` twice in a row. Spring Security marks
  every orderflow response `Cache-Control: no-store`, and the gateway rightly refused to cache those. The fix
  belonged in orderflow: the catalog now says `public, max-age=30`.
- **Two services crash-looped on Kubernetes but not in Compose.** Kubernetes injects variables for every Service
  into each pod, including `REDIS_PORT=tcp://10.96.117.166:6379`. orderflow reads `REDIS_PORT` as a port number.
  `enableServiceLinks: false` turns that off.
- **A smoke test that could not fail the right way.** The first rate-limit check sent 80 requests one after
  another, slowly enough that the bucket refilled as fast as it drained. It now sends 150 at a time, 50 in
  parallel.

## Decisions

- **Fail open.** If Redis is unreachable, requests are let through uncached and unlimited, and the gateway logs
  it. An outage of a helper shouldn't become an outage of the shop.
- **Verify tokens at the edge and in the services.** The gateway saves the services work; the services still
  check, so nothing depends on the gateway being the only way in.
- **Cache only what the service allows.** The gateway reads `Cache-Control` rather than guessing which routes are
  safe.
- **Metrics on their own port**, so they are never served to the internet by mistake.

## What I'd do next

- Use the upstream's `max-age` as the cache TTL instead of one fixed TTL.
- Stale-while-revalidate: serve the expired entry while one request refreshes it.
- Trace requests through the gateway into orderflow with OpenTelemetry.
- Deploy to Azure Kubernetes Service.
