// Mixed storefront traffic for watching the Grafana dashboard: browsers on the cached
// catalog, signed-in shoppers checking their orders (a few hit the rate limit), and
// anonymous clients probing private routes (401 at the edge).
// k6 sends from one IP, so run the gateway with high ANON_* and LOGIN_* limits:
//   ANON_BURST=100000 ANON_PER_SECOND=100000 LOGIN_BURST=50 docker compose up -d edgegate
import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE = __ENV.BASE_URL || 'http://localhost:8080';
const DURATION = __ENV.DURATION || '3m';

export const options = {
  setupTimeout: '5m',
  scenarios: {
    browse: { executor: 'constant-arrival-rate', rate: 200, timeUnit: '1s', duration: DURATION,
      preAllocatedVUs: 50, exec: 'browse' },
    shoppers: { executor: 'constant-vus', vus: 3, duration: DURATION, exec: 'shop' },
    probes: { executor: 'constant-arrival-rate', rate: 5, timeUnit: '1s', duration: DURATION,
      preAllocatedVUs: 5, exec: 'probe' },
  },
};

// Sign-up and login are rate limited per IP (that is the point), and k6 is one IP, so wait
// out any 429 instead of carrying on with no token. Failing here beats a dashboard full of 401s.
function signIn(i) {
  const email = `shopper${i}@example.co.ke`;
  const params = { headers: { 'Content-Type': 'application/json' } };
  for (let attempt = 0; attempt < 12; attempt++) {
    const reg = http.post(`${BASE}/api/auth/register`,
      JSON.stringify({ email, password: 'Load-test-2026', fullName: `Shopper ${i}` }), params);
    if (reg.status === 429) {
      sleep(Number(reg.headers['Retry-After'] || 5));
      continue;
    }
    const res = http.post(`${BASE}/api/auth/login`, JSON.stringify({ email, password: 'Load-test-2026' }), params);
    if (res.status === 200) return res.json('accessToken');
    sleep(Number(res.headers['Retry-After'] || 5));
  }
  throw new Error(`shopper ${i} could not sign in`);
}

export function setup() {
  return { tokens: [0, 1, 2].map(signIn) };
}

export function browse() {
  const page = Math.floor(Math.random() * 3);
  check(http.get(`${BASE}/api/products?page=${page}&size=8`), { ok: (r) => r.status === 200 });
}

export function shop(data) {
  const token = data.tokens[__VU % data.tokens.length];
  // about 30 requests a second each: above the 20/s refill, so some get 429
  http.get(`${BASE}/api/orders?limit=5`, { headers: { Authorization: `Bearer ${token}` } });
  sleep(0.03);
}

export function probe() {
  http.get(`${BASE}/api/orders`);
}
