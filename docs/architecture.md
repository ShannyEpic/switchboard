# Architecture and design decisions

```mermaid
flowchart LR
    SDK[OpenAI SDK / HTTP client] -->|Bearer application key| G[Go gateway]
    Browser[Dashboard browser] -->|HttpOnly session| Next[Next.js server]
    Next -->|Server-held keys| G
    G -->|Atomic quota + opt-in exact cache| Redis[(Redis)]
    G --> Primary[Primary provider]
    G -->|Bounded retry / fallback| Secondary[Fallback provider]
    G -->|Bounded asynchronous queue| PG[(PostgreSQL)]
    PG -->|24h aggregates + latest 50| Next
```

## Routing

The gateway exposes the OpenAI **chat completions subset**, including streaming, and `/v1/models`. It is not a complete implementation of the OpenAI API. Clients use one logical model (`switchboard`); configuration maps it to an ordered list of upstream models. Providers must implement the OpenAI chat-completions protocol. This does not translate Anthropic's native Messages API.

A request has a 30-second overall deadline and each upstream attempt has a 10-second deadline by default. Retries apply to network errors, 408, 429, and 5xx. Backoff is bounded exponential (100 ms for the default one retry). Authentication and model-not-found failures move directly to the next provider. Other client errors terminate immediately. Upstream error bodies and credentials are never forwarded or logged.

Once an SSE response is committed, it cannot fail over safely: replaying a partial answer would duplicate output. Interrupted streams are recorded as errors even though the HTTP response already began with 200. The caller must detect a missing `[DONE]` marker. Streams are bounded by the attempt timeout, including generation time; increase it for longer completions. No automatic resumption is implemented.

There is no circuit breaker yet: every uncached request attempts the primary first. An outage therefore increases latency and attempt count. Retries can duplicate billed work when an upstream finishes after a network error. No exactly-once billing guarantee is made.

## Caching and limits

Caching requires `X-Switchboard-Cache: true` and a nonstreaming request. Responses expire after 300 seconds by default. Keys hash the application identity, provider configuration (including price and route changes), and canonical request JSON. The full request, including generation settings and tool definitions, participates in the hash. A cached response intentionally reuses the original ID and timestamp. Streaming and stochastic traffic are never silently cached.

Redis executes quota increments and first-request expiry atomically in Lua. The shared API key has one fixed 60-second window beginning with the first request. Both cache hits and misses count against quota. Redis loss fails the limiter closed with 503; cache misses and cache write failures alone do not fail a completion. The demo uses a single application key; multi-tenant key provisioning is outside this release.

Cache payloads may contain sensitive model output. Redis must stay on a private network. Prompts and response content are not written to PostgreSQL, but cached responses are retained in Redis until expiry.

## Telemetry

A bounded 10,000-event queue keeps SQL writes out of the response path. A worker inserts request metadata into PostgreSQL. Full queues and failed inserts increment a visible dropped-event counter. This is best-effort operational telemetry, not a billing ledger. The counter is process-local and resets on restart; multiple gateway replicas need external aggregation. Graceful shutdown drains the queue after handlers finish.

`latency_ms` spans validation through response handling. `overhead_ms` subtracts elapsed time spent inside upstream attempts, including body consumption. It includes Redis operations and retry backoff. For streaming, downstream write time is included in upstream time, so this metric is not a pure CPU or network-overhead measurement. Use controlled nonstreaming benchmark runs for overhead claims.

Token costs are estimates from provider-reported usage and configured per-million-token prices. Missing usage is marked unknown. Failed upstream attempts may still be billed and are not estimated. Cache savings represent the avoided estimate for identical cached responses, not a verified reduction on a provider invoice. Mock prices and token counts are synthetic.

## Dashboard boundary

The Next.js server holds the application and administration keys. A password login issues an HMAC-signed, HttpOnly, SameSite=Strict cookie expiring after 12 hours. Mutating dashboard routes verify Origin. Set `COOKIE_SECURE=true` behind HTTPS and configure `DASHBOARD_ORIGIN` exactly. A small process-local login throttle is suitable for the single-instance local demo; public production deployments require a durable edge limiter and an identity provider. The dashboard is not a multi-user management console.

## Storage lifecycle

The initial schema is created idempotently at startup. Future schema changes should use versioned migrations. Requests currently have no automatic retention policy. Schedule deletion or partitioning before sustained traffic. PostgreSQL storage survives `docker compose down`; `down -v` intentionally deletes it.
