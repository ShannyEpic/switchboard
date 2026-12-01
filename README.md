# Switchboard

**One endpoint. Multiple providers. A clear view of every request.**

An OpenAI-compatible chat gateway in Go with bounded retries, ordered provider fallback, SSE streaming, Redis rate limits and opt-in response caching, PostgreSQL telemetry, and a Next.js control room.

Built as a self-hosted engineering portfolio project. The included demo uses deterministic mock providers, so you can explore routing and outages without an API bill. Real upstreams are configured separately.

> Verification status: gateway unit tests pass with race detection (80.6% gateway statement coverage), and the Next.js production build passes. Full-stack execution and performance measurements remain unverified. See the [verification record](docs/verification.md) and [benchmark methodology](docs/benchmarks.md).

## Run locally

Requirements: Docker Engine/Desktop with Compose v2. For native development: Go 1.26+, Node 22+, Redis 7.4+, and PostgreSQL 17+.

```sh
cp .env.example .env
# The example credentials are for localhost only.
docker compose up --build -d --wait
```

Open **http://localhost:3000** and sign in with `DASHBOARD_PASSWORD` from `.env`. The dashboard includes 24-hour metrics, recent request history, error/cache filters, and a streaming playground. It starts empty and displays actual recorded requests.

The gateway listens at **http://localhost:8080**. Both published ports bind to loopback. Redis and PostgreSQL have no host ports.

```sh
curl http://localhost:8080/v1/chat/completions \
  -H 'Authorization: Bearer local-demo-key-change-me' \
  -H 'Content-Type: application/json' \
  -d '{"model":"switchboard","messages":[{"role":"user","content":"Hello, Switchboard"}]}'
```

Use `"stream":true` and `curl -N` for SSE. To cache a nonstreaming response, add `-H 'X-Switchboard-Cache: true'`. Inspect `X-Switchboard-Provider`, `X-Switchboard-Attempts`, `X-Switchboard-Cache`, and `X-Request-Id` response headers.

An existing OpenAI SDK client can use `base_url="http://localhost:8080/v1"`, the gateway application key, and model `switchboard`. Only the chat completions subset and model list are supported; Responses, embeddings, audio, and image APIs are not implemented.

## Features

| Capability | Behavior |
| --- | --- |
| Provider routing | Ordered OpenAI-compatible providers with configurable upstream models |
| Retries | Bounded attempts, exponential backoff, request and attempt deadlines |
| Streaming | Incremental SSE forwarding and usage capture; no replay after commitment |
| Rate limiting | Shared Redis atomic fixed-window quota; fail closed on limiter outages |
| Response caching | Explicit opt-in, identity/request/route-isolated keys and TTL |
| Analytics | Metadata-only PostgreSQL logs, latency, retries, estimated token cost |
| Dashboard | Password session, live telemetry, request filters, streaming playground |
| Operations | Health/readiness probes, graceful shutdown, JSON logs, non-root containers |
| Testing | Go behavior tests, full-stack smoke script, outage CI, k6 scenarios |

## Connect real providers

Edit `config/providers.json`: each provider needs a base URL ending in `/v1`, an upstream model, and the **name** of an environment variable containing its API key. Put credentials in `.env`, never in the JSON file. Compose forwards `PRIMARY_API_KEY` and `FALLBACK_API_KEY`. Add explicit environment entries if you use other variable names. Verify prices with your provider; example prices are illustrative.

```json
{
  "name": "primary",
  "base_url": "https://YOUR_OPENAI_COMPATIBLE_HOST/v1",
  "api_key_env": "PRIMARY_API_KEY",
  "model": "YOUR_PROVIDER_MODEL",
  "input_per_million": 0.15,
  "output_per_million": 0.60
}
```

Restart the gateway after changing configuration: `docker compose restart gateway`. Configure TLS for remote providers. The logical client-facing model defaults to `switchboard`; changing it also requires updating the playground's request model.

## Simulate an outage

```sh
MOCK_PRIMARY_FAIL=true docker compose up -d --force-recreate mock-primary
# Send a new uncached request: X-Switchboard-Provider should be fallback.
MOCK_PRIMARY_FAIL=false docker compose up -d --force-recreate mock-primary
```

The dashboard records the selected provider and attempt count. A healthy fallback protects completion success but retries still add latency.

## Validate

```sh
go mod tidy
gofmt -w cmd internal
go test -race ./...
go vet ./...
cd dashboard
npm install
npm run typecheck
npm run build
```

With Compose running, export `.env` and run the smoke script:

```sh
set -a
. ./.env
set +a
python3 scripts/smoke.py
```

GitHub Actions runs Go tests with race detection, a dashboard build, and Docker integration checks with both healthy and failed primary providers. Do not infer CI passed from the presence of the workflow file.

## Deploy and operate

Use Docker Compose on a Linux host. Before exposing the service, replace all example credentials, put the gateway and dashboard behind a TLS reverse proxy, set `DASHBOARD_ORIGIN` and `COOKIE_SECURE=true`, restrict administration/network access, configure PostgreSQL backups and retention, and add a durable login rate limiter or identity provider. This is a single-operator deployment, not a hosted multi-tenant service.

- `GET /healthz`: process liveness.
- `GET /readyz`: Redis and PostgreSQL readiness (not upstream model health).
- `GET /admin/overview`: admin-key-protected 24-hour aggregates and latest 50 requests.
- `docker compose logs -f gateway`: structured operational logs without prompts or API keys.
- `docker compose down`: stop services while preserving PostgreSQL data.

Analytics are best effort and show dropped-event counts; they are not a billing ledger. Cost estimates omit unknown usage and failed attempts. Provider outages may therefore cost more than the displayed estimate. See [architecture and tradeoffs](docs/architecture.md).

## Repository map

```text
cmd/                Gateway and deterministic mock-provider executables
internal/gateway/   Routing, authentication, SSE, validation, behavior tests
internal/storage/   Redis cache/limiter and PostgreSQL telemetry
config/             Provider order, model mapping, prices, limits and timeouts
dashboard/          Next.js dashboard and server-side credential boundary
benchmarks/         k6 load/replay scenario and generated result directory
scripts/            Full-stack smoke checks and release helper
docs/               Architecture, operational tradeoffs, benchmark protocol
```

## Resume wording

Until measured benchmarks are available:

> Built an OpenAI-compatible Go gateway with bounded retries, provider fallback, SSE streaming, Redis rate limiting and response caching; added PostgreSQL request telemetry and a Next.js dashboard. Created Docker deployment, automated behavior/integration tests, and reproducible k6 load and outage scenarios.

Add quantified results only after recording the workload, environment, raw data, and limitations in a benchmark report.

## License

MIT. See [LICENSE](LICENSE).
