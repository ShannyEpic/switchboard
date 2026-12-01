# Benchmark protocol

**No throughput, overhead, availability, or cost-reduction claim is currently certified.** The resume figures 99.9%, 1,000 requests/second, <5 ms p99 overhead, and 40% cost reduction are targets until measured. A passing unit test is not a load test; a mock-provider test is not evidence of real-provider availability.

## Reproduce

1. Start the stack with `make up` and run `make smoke` with the variables from `.env` exported.
2. Install k6. Raise `rate_limit_per_minute` in `config/providers.json` to at least `RATE * 60 * 2` for the benchmark, then restart the gateway. The default 120/minute quota intentionally rejects a high-rate test.
3. Use a fresh database/isolated test deployment for each experiment, or record run start/end timestamps and query only that interval. Do not delete a database with valuable data.
4. Export the gateway key and run:

```sh
set -a
. ./.env
set +a
RATE=100 DURATION=30s k6 run benchmarks/load.js
# Increase load only after observing healthy CPU, memory, and dependency metrics.
RATE=1000 DURATION=60s k6 run benchmarks/load.js
```

`benchmarks/results/latest.json` records the k6 summary and is ignored by Git. Copy reviewed, sanitized measurements into a separately named report before publication. The test fails if success is below 99.9% or any scheduled iterations are dropped. Check offered load *and achieved throughput*, not just the requested rate. k6 latency is client-observed end-to-end latency, not gateway overhead.

## Provider outage

```sh
MOCK_PRIMARY_FAIL=true docker compose up -d --force-recreate mock-primary
RATE=100 DURATION=60s k6 run benchmarks/load.js
# Restore the primary after recording the experiment.
MOCK_PRIMARY_FAIL=false docker compose up -d --force-recreate mock-primary
```

This tests an immediate HTTP 503 failure. Separately test slow/time-out failures, unavailable fallback, Redis failure, and interrupted SSE streams. No-retry and failover unit tests cover logical behavior; deployment fault testing covers the real dependencies.

## Cache experiment

Run once with `CACHE=false` and once with `CACHE=true` using the same dataset and request count. The provided replay mode repeats a single prompt to isolate the cache path; it does not represent realistic prompt diversity and is expected to approach a very high hit rate after warmup. For a defensible 40% claim, create and document a representative trace with a known repetition distribution and compare token-priced cost estimates over the exact run intervals. Report cache-hit rate, TTL, concurrency, warm/cold cache, known-usage coverage, and the price schedule. Do not call a synthetic token estimate a measured invoice saving.

## Isolate gateway processing overhead

Query the recorded `overhead_ms` over the exact experiment interval, excluding streams and identifying cache hits/misses separately:

```sql
SELECT count(*), cached,
       percentile_cont(0.99) WITHIN GROUP (ORDER BY overhead_ms) AS p99_overhead_ms
FROM requests
WHERE at >= 'YOUR_RUN_START'::timestamptz
  AND at < 'YOUR_RUN_END'::timestamptz AND NOT stream
GROUP BY cached;
```

Confirm dropped events are zero. Also run a direct-to-mock baseline with equivalent client load to understand transport effects; subtracting two p99 values is **not** the p99 of per-request overhead.

## Report template

Record commit SHA, UTC time, OS, CPU/core count, memory, Docker resource limits, Go/Redis/Postgres/k6 versions, provider latency/failure mode, timeout/retry configuration, offered/achieved rate, duration, warmup, errors, dropped iterations, dropped telemetry, p50/p95/p99 end-to-end latency, processing-overhead p99, and cache/price assumptions. Repeat runs to report variability. Publish raw summaries alongside the report.
