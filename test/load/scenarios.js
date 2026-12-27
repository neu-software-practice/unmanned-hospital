import http from 'k6/http';
import { check } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';
import exec from 'k6/execution';

const GATEWAY_URL = (__ENV.GATEWAY_URL || 'http://127.0.0.1:8080').replace(/\/+$/, '');
const SCENARIO = (__ENV.SCENARIO || 'C01').toUpperCase();
const WARMUP_DURATION = __ENV.WARMUP_DURATION || '15s';
const STEADY_DURATION = __ENV.STEADY_DURATION || '60s';
const RUN_ID = __ENV.RUN_ID || String(Date.now());
const DOCTOR_USERNAME = __ENV.DOCTOR_USERNAME || 'doc_zhang';
const DOCTOR_PASSWORD = __ENV.DOCTOR_PASSWORD || '123456';
const PATIENT_PREFIX = __ENV.PATIENT_PREFIX || `load_p_${RUN_ID}`;
const PATIENT_COUNT = Number(__ENV.PATIENT_COUNT || 20);

const DEFAULT_VUS = {
  C01: 40,
  C04: 20,
  C05: 30,
  C06: 30,
};
const VUS = Number(__ENV.VUS || DEFAULT_VUS[SCENARIO] || 20);

export const steadyLatency = new Trend('steady_tx_duration', true);
export const steadyOps = new Counter('steady_ops_total');
export const steadyErrRate = new Rate('steady_err_rate');

export const options = {
  setupTimeout: '60s',
  summaryTrendStats: ['avg', 'min', 'med', 'max', 'p(90)', 'p(95)', 'p(99)'],
  scenarios: {
    warmup: {
      executor: 'constant-vus',
      vus: VUS,
      duration: WARMUP_DURATION,
      tags: { phase: 'warmup', scenario: SCENARIO },
    },
    steady: {
      executor: 'constant-vus',
      vus: VUS,
      duration: STEADY_DURATION,
      startTime: WARMUP_DURATION,
      tags: { phase: 'steady', scenario: SCENARIO },
    },
  },
};

function parseJson(res) {
  try {
    return res.json();
  } catch (_) {
    return null;
  }
}

function isSteady() {
  return exec.scenario && exec.scenario.name === 'steady';
}

function recordOp(startMs, ok) {
  if (isSteady()) {
    steadyOps.add(1);
    steadyLatency.add(Date.now() - startMs);
    steadyErrRate.add(!ok);
  }
}

export function setup() {
  const docRes = http.post(
    `${GATEWAY_URL}/v1/auth/doctor/login`,
    JSON.stringify({ username: DOCTOR_USERNAME, password: DOCTOR_PASSWORD }),
    { headers: { 'Content-Type': 'application/json' } },
  );
  const docBody = parseJson(docRes);
  if (docRes.status !== 200 || !docBody || docBody.code !== 0 || !docBody.data.doctor_token) {
    throw new Error(`doctor login failed: ${docRes.status} ${docRes.body}`);
  }

  const patientTokens = [];
  if (SCENARIO === 'C04' || SCENARIO === 'C05') {
    for (let i = 0; i < PATIENT_COUNT; i += 1) {
      const username = `${PATIENT_PREFIX}_${i}`;
      const res = http.post(
        `${GATEWAY_URL}/v1/auth/patient/register`,
        JSON.stringify({ username, password: 'loadpassword123' }),
        { headers: { 'Content-Type': 'application/json' } },
      );
      const body = parseJson(res);
      if (res.status !== 200 || !body || body.code !== 0 || !body.data.patient_token) {
        throw new Error(`patient register failed (${username}): ${res.status} ${res.body}`);
      }
      patientTokens.push(body.data.patient_token);
    }
  }
  return { doctorToken: docBody.data.doctor_token, patientTokens };
}

let iter = 0;

// C01: High-concurrency pharmacy Redis mirror spec query (expects 0 MySQL reads).
function runC01(data) {
  const start = Date.now();
  const res = http.get(
    `${GATEWAY_URL}/v1/doctor/drugs/specs?names=${encodeURIComponent('布洛芬缓释胶囊,对乙酰氨基酚片,阿莫西林胶囊')}`,
    {
      headers: { Authorization: `Bearer ${data.doctorToken}` },
      tags: { name: 'GET /v1/doctor/drugs/specs' },
    },
  );
  const body = parseJson(res);
  const ok = check(res, {
    'C01 status 200': (r) => r.status === 200,
    'C01 code 0': () => body !== null && body.code === 0,
  });
  recordOp(start, ok);
}

// C04: Concurrent wallet recharge and account read contention across patients.
function runC04(data) {
  const vu = exec.vu ? exec.vu.idInTest : 1;
  iter += 1;
  const token = data.patientTokens[(vu - 1) % data.patientTokens.length];
  const reqId = `c04_${RUN_ID}_${vu}_${iter}`;
  const start = Date.now();
  const res = http.post(
    `${GATEWAY_URL}/v1/billing/account/recharge`,
    JSON.stringify({ amount_cents: 100, request_id: reqId }),
    {
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
        'X-Request-ID': reqId,
      },
      tags: { name: 'POST /v1/billing/account/recharge' },
    },
  );
  const body = parseJson(res);
  const ok = check(res, {
    'C04 recharge ok': (r) => r.status === 200 && body !== null && body.code === 0,
  });
  recordOp(start, ok);
}

// C05: Mixed hospital workload (drug specs + doctor directory + patient profile + billing account).
function runC05(data) {
  const r = Math.random() * 10;
  if (r < 5) {
    runC01(data);
    return;
  }
  const vu = exec.vu ? exec.vu.idInTest : 1;
  const token = data.patientTokens[(vu - 1) % data.patientTokens.length];
  const start = Date.now();
  let res;
  if (r < 7.5) {
    res = http.get(`${GATEWAY_URL}/v1/doctors?online_only=true`, {
      headers: { Authorization: `Bearer ${token}` },
      tags: { name: 'GET /v1/doctors' },
    });
  } else if (r < 9) {
    res = http.get(`${GATEWAY_URL}/v1/billing/account?ledger_limit=5`, {
      headers: { Authorization: `Bearer ${token}` },
      tags: { name: 'GET /v1/billing/account' },
    });
  } else {
    res = http.get(`${GATEWAY_URL}/v1/records/profile`, {
      headers: { Authorization: `Bearer ${token}` },
      tags: { name: 'GET /v1/records/profile' },
    });
  }
  const body = parseJson(res);
  const ok = check(res, {
    'C05 status 200': (r2) => r2.status === 200,
    'C05 code 0': () => body !== null && body.code === 0,
  });
  recordOp(start, ok);
}

// C06: Medical record assistant authorized statistics/package lookup under load; gateway 429 is an expected limiter result.
function runC06(data) {
  const start = Date.now();
  const stats = Math.random() < 0.7;
  const url = stats
    ? `${GATEWAY_URL}/v1/medical-record-assistant/statistics?from_ms=0&to_ms=0`
    : `${GATEWAY_URL}/v1/medical-record-assistant/standard-packages?package_kind=ICD10&limit=20`;
  const res = http.get(url, {
    headers: { Authorization: `Bearer ${data.doctorToken}` },
    tags: { name: stats ? 'GET /v1/medical-record-assistant/statistics' : 'GET /v1/medical-record-assistant/standard-packages' },
  });
  const body = parseJson(res);
  const limited = res.status === 429;
  const ok = check(res, {
    'C06 status 200 or rate-limited 429': (r) => r.status === 200 || limited,
    'C06 code 0 or 42901': () => body !== null && (body.code === 0 || (limited && body.code === 42901)),
  });
  recordOp(start, ok);
}

export default function (data) {
  switch (SCENARIO) {
    case 'C01':
      runC01(data);
      break;
    case 'C04':
      runC04(data);
      break;
    case 'C05':
      runC05(data);
      break;
    case 'C06':
      runC06(data);
      break;
    default:
      throw new Error(`unknown scenario: ${SCENARIO}`);
  }
}
