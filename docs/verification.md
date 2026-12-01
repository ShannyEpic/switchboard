# Verification record

This record distinguishes executed checks from checks supplied for a future run.

## Executed in the development workspace

- Go gateway behavior tests passed with `-race`: **80.6% statement coverage** for `internal/gateway`.
- Go vet passed for `internal/gateway` and `cmd/mock-provider` before the final additional behavior tests.
- Next.js production build and strict TypeScript checks passed.
- Release-helper Bash syntax and smoke-test Python syntax passed.

The gateway unit tests inject an HTTP transport and run without sockets. They exercise routing behavior but do not establish real network, Redis, PostgreSQL, or deployment correctness.

## Not yet verified

- Full Go application dependency resolution and compilation.
- Real Redis atomic limiting and cache expiry.
- PostgreSQL inserts, aggregation, and shutdown drain under load.
- Docker image builds and complete Compose startup.
- Browser rendering, accessibility interaction, and authenticated dashboard HTTP flows.
- Full-stack smoke tests, including provider-outage behavior.
- k6 throughput, error rates, p99 processing overhead, or cost-replay results.
- GitHub publication and remote CI.

The development session could not resolve external package hosts, bind local listening ports, or create `.git` metadata. Go was installed through the user's Terminal. Dashboard dependencies were restored from the existing npm cache, and npm normalized the lockfile before the build.

## Complete the remaining checks

With Docker running and network access available, `bash scripts/release.sh` resolves dependencies, formats Go, runs all Go tests/vet, builds the dashboard, starts Compose, and runs the HTTP smoke suite under both healthy and failed-primary conditions. It then publishes to the authenticated `ShannyEpic/switchboard` public repository. It does not run k6 or claim benchmark results. Inspect GitHub Actions after the push, then update this record with the actual commit and results.
