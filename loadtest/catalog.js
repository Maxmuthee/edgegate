// A storefront under load: everyone browses the first pages of the catalog.
// Fixed arrival rate, so a slow mode cannot hide by sending fewer requests.
import http from 'k6/http';
import { check } from 'k6';

const BASE = __ENV.BASE_URL || 'http://localhost:8080';
const RATE = Number(__ENV.RATE || 400);

export const options = {
  scenarios: {
    browse: {
      executor: 'constant-arrival-rate',
      rate: RATE,
      timeUnit: '1s',
      duration: __ENV.DURATION || '30s',
      preAllocatedVUs: 100,
      maxVUs: 1000,
    },
  },
  summaryTrendStats: ['avg', 'p(50)', 'p(95)', 'p(99)', 'max'],
};

export default function () {
  // 3 hot pages, as on a real shop front page
  const page = Math.floor(Math.random() * 3);
  const res = http.get(`${BASE}/api/products?page=${page}&size=8`);
  check(res, { 'status 200': (r) => r.status === 200 });
}
