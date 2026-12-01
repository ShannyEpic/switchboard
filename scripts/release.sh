#!/usr/bin/env bash
# Run from a normal Terminal: the restricted coding session cannot access network or .git.
# Validates the complete stack before creating/pushing the public repository.
set -euo pipefail
cd "$(dirname "$0")/.."
# Docker Desktop can install successfully without adding its CLI to the shell PATH.
# Include the bundle directory for Docker's credential helpers as well.
if [ -x /Applications/Docker.app/Contents/Resources/bin/docker ]; then
  export PATH="${PATH}:/Applications/Docker.app/Contents/Resources/bin"
fi
if ! command -v docker >/dev/null && [ -x "${HOME}/.docker/bin/docker" ]; then
  export PATH="${PATH}:${HOME}/.docker/bin"
fi
for tool in go npm docker gh git python3; do
  command -v "$tool" >/dev/null || { echo "Missing requirement: $tool" >&2; exit 1; }
done
if ! docker info >/dev/null; then
  echo 'Docker CLI found, but the engine is unavailable. Open Docker Desktop and wait for Engine running, then retry.' >&2
  exit 1
fi
if ! docker compose version >/dev/null; then
  echo 'Docker Compose is unavailable. Finish Docker Desktop setup, then retry.' >&2
  exit 1
fi
account=$(gh api user --jq .login)
if [ "$account" != 'ShannyEpic' ]; then
  echo "Expected GitHub account ShannyEpic, got $account. Run gh auth login." >&2
  exit 1
fi
go mod tidy
gofmt -w cmd internal
go vet ./...
go test -race -coverprofile=coverage.out ./...
(cd dashboard && npm install --no-audit --no-fund && npm run typecheck && NEXT_TELEMETRY_DISABLED=1 npm run build)
if [ ! -f .env ]; then cp .env.example .env; fi
set -a
. ./.env
set +a
docker compose up --build -d --wait
python3 scripts/smoke.py
# Restore the primary even if the outage check fails.
restore_primary() { MOCK_PRIMARY_FAIL=false docker compose up -d --force-recreate mock-primary; }
trap restore_primary EXIT
MOCK_PRIMARY_FAIL=true docker compose up -d --force-recreate mock-primary
EXPECT_PROVIDER=fallback python3 scripts/smoke.py
restore_primary
trap - EXIT
if [ ! -d .git ]; then git init -b main; fi
if git remote get-url origin >/dev/null 2>&1; then
  origin=$(git remote get-url origin)
  case "$origin" in
    https://github.com/ShannyEpic/switchboard|https://github.com/ShannyEpic/switchboard.git|git@github.com:ShannyEpic/switchboard.git) ;;
    *) echo "Unexpected origin: $origin. Stopping without changing it." >&2; exit 1;;
  esac
  visibility=$(gh repo view ShannyEpic/switchboard --json visibility --jq .visibility)
  [ "$visibility" = PUBLIC ] || { echo 'Existing repository is not public; stopping without changing visibility.' >&2; exit 1; }
fi
# Include only project sources; never stage .env, dependency directories or raw benchmark artifacts.
git add .gitignore .dockerignore .env.example .github Dockerfile LICENSE Makefile README.md compose.yaml go.mod go.sum cmd internal config dashboard docs scripts benchmarks/load.js benchmarks/results/.gitkeep
if git diff --cached --name-only | grep -E '(^|/)\.env$|node_modules/|\.next/|__pycache__/'; then
  echo 'Unexpected generated or secret-bearing file staged. Stopping.' >&2; exit 1
fi
if ! git diff --cached --quiet; then git commit -m 'Build Switchboard gateway, dashboard, and reproducible validation'; fi
if git remote get-url origin >/dev/null 2>&1; then
  git push -u origin HEAD
else
  gh repo create ShannyEpic/switchboard --public --source=. --remote=origin --push --description 'OpenAI-compatible Go gateway with provider fallback, streaming, Redis caching, PostgreSQL telemetry, and a Next.js dashboard'
fi
echo 'Published: https://github.com/ShannyEpic/switchboard'
echo 'Local checks passed. Verify the GitHub Actions run before tagging a release.'
echo 'Dashboard: http://localhost:3000'
