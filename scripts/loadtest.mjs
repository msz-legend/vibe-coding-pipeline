// scripts/loadtest.mjs — no third-party deps, Node 18+ (tested on Node 25).
// Measures create+complete throughput and latency against a running task-service.
// Env: BASE_URL, WORKERS (default 8), DURATION_MS (default 30000).
const BASE = process.env.BASE_URL || 'http://127.0.0.1:18080';
const WORKERS = Math.max(1, Number(process.env.WORKERS || 8));
const DURATION_MS = Math.max(1000, Number(process.env.DURATION_MS || 30000));
const TARGET_WPS = 350; // 10x of DAU 30w * 10 writes/day ≈ 34.7 writes/s average

const lat = { create: [], complete: [], pending: [], completed: [] };
let errors = 0;
let writes = 0;
let reads = 0;
let seq = 0;

async function req(method, path, user, body) {
  const headers = { 'Content-Type': 'application/json' };
  if (user) headers['X-User-Id'] = user;
  const r = await fetch(BASE + path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let json = null;
  try { json = await r.json(); } catch {}
  return { status: r.status, json };
}

function record(op, ms, ok) {
  lat[op].push(ms);
  if (!ok) errors++;
}

function pct(arr, p) {
  if (!arr.length) return 0;
  const s = [...arr].sort((a, b) => a - b);
  return s[Math.min(s.length - 1, Math.floor(s.length * p))];
}

function stat(name, arr) {
  return `  ${name.padEnd(9)} n=${String(arr.length).padStart(6)}  p50=${pct(arr, 0.5).toFixed(1)}ms  p95=${pct(arr, 0.95).toFixed(1)}ms  p99=${pct(arr, 0.99).toFixed(1)}ms`;
}

async function worker(id) {
  const user = `load-u${id}`;
  let n = 0;
  while (Date.now() - startedAt < DURATION_MS) {
    const title = `load-${id}-${n}`;
    let t = performance.now();
    let r = await req('POST', '/api/tasks', user, {
      title,
      endTime: new Date(Date.now() + 3600_000).toISOString(),
    });
    record('create', performance.now() - t, r.status === 201);
    if (r.status !== 201) { n++; continue; }
    writes++;
    const tid = r.json?.id;
    t = performance.now();
    r = await req('POST', `/api/tasks/${tid}/completion`, user, {});
    record('complete', performance.now() - t, r.status === 200);
    if (r.status === 200) writes++;
    if (++n % 10 === 0) {
      t = performance.now();
      r = await req('GET', `/api/users/${user}/tasks?status=pending&limit=20`, '', undefined);
      record('pending', performance.now() - t, r.status === 200);
      if (r.status === 200) reads++;
      t = performance.now();
      r = await req('GET', `/api/users/${user}/tasks?status=completed&limit=20`, '', undefined);
      record('completed', performance.now() - t, r.status === 200);
      if (r.status === 200) reads++;
    }
  }
}

const health = await req('GET', '/api/health', '', undefined);
if (health.status !== 200) {
  console.error(`FAIL: health check returned ${health.status}`);
  process.exit(1);
}
console.log(`loadtest BASE=${BASE} workers=${WORKERS} duration=${DURATION_MS}ms target=${TARGET_WPS} writes/s`);
const startedAt = Date.now();
await Promise.all(Array.from({ length: WORKERS }, (_, i) => worker(i)));
const elapsed = (Date.now() - startedAt) / 1000;
const wps = writes / elapsed;
console.log('\n==== RESULT ====');
console.log(`  elapsed=${elapsed.toFixed(1)}s  writes=${writes}  reads=${reads}  errors=${errors}`);
console.log(`  writes/s=${wps.toFixed(1)}  (target ${TARGET_WPS})`);
for (const k of Object.keys(lat)) console.log(stat(k, lat[k]));
const ok = errors === 0 && wps >= TARGET_WPS;
console.log(ok ? '\nLOADTEST PASS' : `\nLOADTEST FAIL (errors=${errors}, writes/s=${wps.toFixed(1)})`);
process.exit(ok ? 0 : 1);
