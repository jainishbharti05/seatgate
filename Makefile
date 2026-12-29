# Run `make` to list the commands.
.DEFAULT_GOAL := help
# OBSERVE=1 adds Jaeger, Prometheus and Grafana to any command that starts SeatGate.
COMPOSE := docker compose -f deploy/compose.yaml $(if $(OBSERVE),-f deploy/compose.observability.yaml)
export OBSERVERS := $(if $(OBSERVE),jaeger prometheus grafana)
# STATICCHECK finds likely bugs, GOVULNCHECK calls to code with known security holes.
STATICCHECK := go run honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.11.0
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0
GITLEAKS := docker run --rm -v "$(CURDIR):/repo" ghcr.io/gitleaks/gitleaks:v8.30.1 git --redact --no-banner
export STRIPE_CLI_VERSION := v1.57.0
STRIPE_CLI := stripe/stripe-cli:$(STRIPE_CLI_VERSION)
# With your user, so the files it downloads belong to you.
TERRAFORM ?= docker run --rm --user "$$(id -u):$$(id -g)" -v "$(CURDIR)/deploy/terraform:/tf" -w /tf hashicorp/terraform:1.17.3
# A value from .env, without the quotes that some people put around it.
from_env = $$(sed -n 's/^$(1)=//p' .env | tr -d "\"' \r")
SHOW_OBSERVERS = $(if $(OBSERVE),echo "Dashboard: http://localhost:3000  Alerts: http://localhost:9090/alerts  Traces: http://localhost:16686",:)
DEMO_EVENT := 00000000-0000-4000-8000-000000000001

.PHONY: help up up-stripe down seed import-movies logs psql check-seats test test-holds test-gate test-cancel test-waitroom test-payments test-crash test-stripe web test-web test-browser test-alerts check-alert load-spike load-sale load-cancel load-limits load-compare demo-failure test-terraform aws-up aws-down aws-check lint lint-web audit generate scan hooks

help: ## List the commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  make %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

up: ## Build and start everything on localhost:8080, OBSERVE=1 adds traces, metrics and alerts
	$(COMPOSE) up --build --detach --wait --remove-orphans web worker redis mailpit fakepay $(OBSERVERS)
	@$(SHOW_OBSERVERS)

# The CLI gives the same webhook secret every time for one Stripe account.
up-stripe: .env ## The same, but pay in the Stripe sandbox with the keys from .env
	@export STRIPE_API_KEY="$(call from_env,STRIPE_SECRET_KEY)"; \
	STRIPE_WEBHOOK_SECRET=$$(docker run --rm -e STRIPE_API_KEY $(STRIPE_CLI) listen --print-secret) || \
		{ echo "The Stripe CLI failed. Check STRIPE_SECRET_KEY in .env."; exit 1; }; \
	export STRIPE_WEBHOOK_SECRET; \
	$(COMPOSE) -f deploy/compose.stripe.yaml --env-file .env up --build --detach --wait --remove-orphans web worker redis mailpit stripe $(OBSERVERS)
	@$(SHOW_OBSERVERS)

.env:
	@echo "Copy .env.example to .env and put your Stripe sandbox keys in it."; exit 1

down: ## Stop everything and keep the data
	$(COMPOSE) down --remove-orphans

seed: ## Add sample movies and shows in three cities, and a demo event with 500 seats
	$(COMPOSE) exec -T postgres psql -U seatgate -d seatgate -v ON_ERROR_STOP=1 -q < api/db/seed.sql
	@echo "What is on: http://localhost:8080"
	@echo "Seat map: http://localhost:8080/events/$(DEMO_EVENT)"

import-movies: ## Copy films that are in cinemas now from TMDB (needs `make up` and the free token in .env)
	@export TMDB_READ_TOKEN="$(if $(wildcard .env),$(call from_env,TMDB_READ_TOKEN))"; \
	test -n "$$TMDB_READ_TOKEN" || { echo "There is no TMDB_READ_TOKEN in .env. docs/RUNNING.md says how to get one. Until then the sample films stay."; exit 1; }; \
	$(COMPOSE) run --rm --no-deps -T -e TMDB_READ_TOKEN -e TMDB_API_BASE worker import-movies
	@echo "Films: http://localhost:8080/?category=movie"

logs: ## Follow the logs of our own services
	$(COMPOSE) logs --follow web api worker fakepay

psql: ## Open a SQL prompt in the local database
	$(COMPOSE) exec postgres psql -U seatgate -d seatgate

check-seats: ## Day 1 check: the demo event has 500 seats
	@n=$$(curl -fsS localhost:8080/api/events/$(DEMO_EVENT)/seats | grep -o '"state":' | wc -l | tr -d ' '); \
	echo "$$n seats"; test "$$n" = 500

test: ## Run all Go tests with the race detector (needs Docker)
	cd api && go test -race ./...
	cd api && go test -race -tags lockbench ./internal/lockbench

test-holds: ## Day 2 check: one seat never has two owners (needs Docker)
	cd api && go test -race -count=1 -v ./internal/hold

test-payments: ## Day 4 check: any webhook trouble gives one booking and one capture (needs Docker)
	cd api && go test -race -count=1 -v ./internal/payment ./internal/fakepay

test-gate: ## One ticket lets in one person, however many gates scan it (needs Docker)
	cd api && go test -race -count=1 -v ./internal/gate

test-cancel: ## Canceling frees the seats and refunds once, also when a gate scans at that moment (needs Docker)
	cd api && go test -race -count=1 -v ./internal/booking

test-waitroom: ## Day 7 check: the admission rate and the queue order hold (needs Docker)
	cd api && go test -race -count=1 -v ./internal/waitroom

test-crash: ## Day 5 check: kill the api and the worker at every step of a payment (needs Docker)
	cd api && go test -race -count=1 -v -run TestCrash ./cmd/seatgate

test-stripe: .env ## Compare fakepay with the real Stripe sandbox (needs the keys in .env)
	@export STRIPE_SECRET_KEY="$(call from_env,STRIPE_SECRET_KEY)" SEATGATE_USE_STRIPE=1; \
	cd api && go test -count=1 -v -run TestFakepayAndStripe ./internal/payment

web/node_modules: web/package-lock.json
	cd web && npm ci
	@touch web/node_modules

web: web/node_modules ## Run the web app on localhost:5173 and reload it on changes (needs Node and `make up`)
	cd web && npm run dev

test-web: web/node_modules ## Test the parts of the web app that need no browser (needs Node)
	cd web && npm test

test-browser: web/node_modules ## Hold and buy seats in real browsers (needs Node and `make up`)
	@test -n "$$CHROMIUM_PATH" || (cd web && npx playwright install chromium)
	cd web && npm run test:browser

test-alerts: ## Test the alert rules with made-up numbers (needs Docker)
	docker run --rm -v "$(CURDIR)/deploy/prometheus:/rules:ro" -w /rules --entrypoint promtool prom/prometheus:v3.17.0 test rules alerts.test.yml

check-alert: ## Day 11 check: a hold is one trace, and stopping the worker fires an alert (needs `make up OBSERVE=1`)
	COMPOSE="docker compose -f deploy/compose.yaml -f deploy/compose.observability.yaml" sh deploy/prometheus/check-alert.sh

load-spike: ## Day 6 check: a crowd buys 500 seats at once, SHOPPERS=1000 of them (needs Docker)
	COMPOSE="$(COMPOSE)" SHOPPERS="$(SHOPPERS)" sh loadtest/run.sh spike

load-sale: ## Day 8 check: the same crowd, but it has to wait in line (needs Docker)
	COMPOSE="$(COMPOSE)" SHOPPERS="$(SHOPPERS)" sh loadtest/run.sh sale

load-cancel: ## Buyers cancel while others buy the same seats: none sold twice, each refund paid once (needs Docker)
	COMPOSE="$(COMPOSE)" SHOPPERS="$(SHOPPERS)" sh loadtest/run.sh cancel

load-limits: ## Day 9 check: people who go too fast get 429, and others can still buy (needs Docker)
	COMPOSE="$(COMPOSE)" sh loadtest/run.sh limits

load-compare: ## Day 12 check: Postgres holds against Redis locks, about 20 minutes (needs Docker and `make down`)
	SHOPPERS="$(SHOPPERS)" sh loadtest/compare.sh

demo-failure: ## Day 13 check: parts of the system are killed during a sale, about 6 minutes (needs Docker)
	COMPOSE="$(COMPOSE)" SHOPPERS="$(SHOPPERS)" sh loadtest/run.sh failure

test-terraform: ## Day 14 check: the AWS setup is valid. Needs no AWS account and creates nothing (needs Docker)
	$(TERRAFORM) fmt -check -diff -recursive
	$(TERRAFORM) init -backend=false -lockfile=readonly -input=false
	$(TERRAFORM) validate
	$(TERRAFORM) test

aws-up: ## COSTS MONEY and was never tried: SeatGate on AWS, read deploy/terraform/README.md first
	@ALLOWED_CIDR="$(ALLOWED_CIDR)" BUDGET_EMAIL="$(BUDGET_EMAIL)" sh deploy/terraform/aws.sh up

aws-down: ## Delete everything that aws-up made
	@sh deploy/terraform/aws.sh down

aws-check: ## List what is still there after aws-down
	@sh deploy/terraform/aws.sh check

lint: ## Check formatting, common mistakes, go.mod and generated code
	cd api && test -z "$$(gofmt -l . | tee /dev/stderr)"
	cd api && go vet ./...
	cd api && go vet -tags lockbench ./...
	cd api && $(STATICCHECK) ./...
	cd api && $(STATICCHECK) -tags lockbench ./...
	@cd api && ! go list -deps ./cmd/... | grep lockbench || { echo "the real service must not contain the Redis-lock version"; exit 1; }
	cd api && go mod tidy -diff
	cd api && $(SQLC) diff

lint-web: web/node_modules ## Check the types and common mistakes in web/ (needs Node)
	cd web && npm run typecheck && npm run lint

audit: ## Look for known security holes in the libraries we use (needs Node)
	cd api && $(GOVULNCHECK) ./...
	cd web && npm audit

generate: ## Rebuild the Go code for the SQL in api/db/queries
	cd api && $(SQLC) generate

scan: ## Search the git history for secrets
	$(GITLEAKS) /repo

hooks: ## Block commits that contain secrets (run once per clone)
	git config core.hooksPath .githooks
