.PHONY: up down test check smoke bench
up:
	docker compose up --build -d --wait
down:
	docker compose down
test:
	go test -race ./...
check:
	go vet ./...
	cd dashboard && npm run typecheck && npm run build
smoke:
	python3 scripts/smoke.py
bench:
	k6 run benchmarks/load.js
