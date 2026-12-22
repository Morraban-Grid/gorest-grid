// Load tests for NFR-02 (hold creation on one hot slot) and NFR-03 (slot reads).
// Run one scenario at a time with: make load
import http from 'k6/http';
import { check } from 'k6';
import exec from 'k6/execution';

const base = __ENV.BASE_URL;
const scenario = __ENV.SCENARIO;
const admin = { headers: { Authorization: 'Bearer dev-admin-key', 'Content-Type': 'application/json' } };
const rate = scenario === 'holds' ? 200 : 500;
const target = scenario === 'holds' ? 150 : 50;

export const options = {
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  scenarios: {
    [scenario]: {
      executor: 'constant-arrival-rate',
      rate,
      timeUnit: '1s',
      duration: __ENV.DURATION || '60s',
      preAllocatedVUs: 100,
      maxVUs: 500,
    },
  },
  thresholds: {
    'http_req_duration{kind:measured}': [`p(99)<${target}`],
    checks: ['rate==1'],
    dropped_iterations: ['count==0'],
  },
};

export function setup() {
  const body = JSON.stringify({ name: 'load', capacity: 1000000, max_per_client: 1000000 });
  return { slot: http.post(`${base}/v1/slots`, body, admin).json('id') };
}

export default function (data) {
  const headers = { Authorization: 'Bearer dev-client-key', 'Content-Type': 'application/json' };
  const tags = { kind: 'measured' };
  if (scenario === 'holds') {
    headers['Idempotency-Key'] = `load-${data.slot}-${exec.scenario.iterationInTest}`;
    const res = http.post(`${base}/v1/slots/${data.slot}/holds`, '{"quantity":1}', { headers, tags });
    check(res, { created: (r) => r.status === 201 });
  } else {
    const res = http.get(`${base}/v1/slots/${data.slot}`, { headers, tags });
    check(res, { ok: (r) => r.status === 200 });
  }
}
