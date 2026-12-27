# Run `make` to list the commands.
.DEFAULT_GOAL := help
COMPOSE := docker compose -f deploy/compose.yaml
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0
GITLEAKS := docker run --rm -v "$(CURDIR):/repo" ghcr.io/gitleaks/gitleaks:v8.30.1 git --redact --no-banner
DEMO_EVENT := 00000000-0000-4000-8000-000000000001

.PHONY: help up down seed logs psql check-seats test test-holds test-payments web test-browser lint generate scan hooks

help: ## List the commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  make %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

up: ## Build and start everything on localhost:8080
	$(COMPOSE) up --build --detach --wait web worker redis fakepay

down: ## Stop everything and keep the data
	$(COMPOSE) down

seed: ## Add a demo event with 500 seats
	$(COMPOSE) exec -T postgres psql -U seatgate -d seatgate -v ON_ERROR_STOP=1 -q < api/db/seed.sql
	@echo "Seat map: http://localhost:8080/events/$(DEMO_EVENT)"

logs: ## Follow the logs of our own services
	$(COMPOSE) logs --follow web api worker fakepay

psql: ## Open a SQL prompt in the local database
	$(COMPOSE) exec postgres psql -U seatgate -d seatgate

check-seats: ## Day 1 check: the demo event has 500 seats
	@n=$$(curl -fsS localhost:8080/api/events/$(DEMO_EVENT)/seats | grep -o '"state":' | wc -l | tr -d ' '); \
	echo "$$n seats"; test "$$n" = 500

test: ## Run all Go tests with the race detector (needs Docker)
	cd api && go test -race ./...

test-holds: ## Day 2 check: one seat never has two owners (needs Docker)
	cd api && go test -race -count=1 -v ./internal/hold

test-payments: ## Day 4 check: any webhook trouble gives one booking and one capture (needs Docker)
	cd api && go test -race -count=1 -v ./internal/payment ./internal/fakepay

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

web: web/node_modules ## Run the web app on localhost:5173 and reload it on changes (needs Node and `make up`)
	cd web && npm run dev

test-browser: web/node_modules ## Day 3 check: two browsers can't hold the same seat (needs Node and `make up`)
	@test -n "$$CHROMIUM_PATH" || (cd web && npx playwright install chromium)
	cd web && npm run typecheck && npm run test:browser

lint: ## Check formatting, common mistakes, go.mod and generated code
	cd api && test -z "$$(gofmt -l . | tee /dev/stderr)"
	cd api && go vet ./...
	cd api && go mod tidy -diff
	cd api && $(SQLC) diff

generate: ## Rebuild the Go code for the SQL in api/db/queries
	cd api && $(SQLC) generate

scan: ## Search the git history for secrets
	$(GITLEAKS) /repo

hooks: ## Block commits that contain secrets (run once per clone)
	git config core.hooksPath .githooks
