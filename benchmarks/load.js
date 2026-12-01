import http from "k6/http";
import { check } from "k6";
import { Rate } from "k6/metrics";
const success = new Rate("completion_success");
const cacheHits = new Rate("cache_hits");
const rate = Number(__ENV.RATE || 100);
export const options = {
  scenarios: {
    traffic: {
      executor: "constant-arrival-rate",
      rate,
      timeUnit: "1s",
      duration: __ENV.DURATION || "30s",
      preAllocatedVUs: 100,
      maxVUs: 500,
    },
  },
  thresholds: {
    completion_success: ["rate>=0.999"],
    dropped_iterations: ["count==0"],
    http_req_failed: ["rate<0.001"],
  },
};
export default function () {
  const content =
    __ENV.CACHE === "true"
      ? "fixed-replay-prompt"
      : `unique-${__VU}-${__ITER}-${Date.now()}`;
  const r = http.post(
    `${__ENV.GATEWAY_URL || "http://localhost:8080"}/v1/chat/completions`,
    JSON.stringify({
      model: "switchboard",
      messages: [{ role: "user", content }],
    }),
    {
      headers: {
        Authorization: `Bearer ${__ENV.GATEWAY_API_KEY}`,
        "Content-Type": "application/json",
        "X-Switchboard-Cache": __ENV.CACHE || "false",
      },
      timeout: "35s",
    }
  );
  success.add(r.status === 200);
  cacheHits.add(r.headers["X-Switchboard-Cache"] === "HIT");
  check(r, { completed: r.status === 200 });
}
export function handleSummary(data) {
  return {
    "benchmarks/results/latest.json": JSON.stringify(data, null, 2),
    stdout:
      JSON.stringify(
        {
          success: data.metrics.completion_success.values,
          latency: data.metrics.http_req_duration.values,
          dropped: data.metrics.dropped_iterations?.values,
        },
        null,
        2
      ) + "\n",
  };
}
