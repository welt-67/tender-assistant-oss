TOOLS := docker compose --profile tools run --rm tools
E2E   := docker compose -f compose.yaml -f compose.e2e.yaml

TEST_DATABASE_URL ?= postgres://tender:tender@localhost:5432/tender_test?sslmode=disable
EVAL_DATABASE_URL ?= $(TEST_DATABASE_URL)

.PHONY: up up-auth up-all up-nrw up-sources down reset logs generate test test-go test-sources test-e2e test-browser test-docker tools-shell test-live-nrw test-sidecar test-web coverage fixtures eval-data eval eval-up

up: ## Full stack, demo mode without login, at http://localhost:8090
	docker compose up -d --build
	@echo "App: http://localhost:8090 (demo, no login) · Mail: http://localhost:8025"

up-auth: ## Same stack with Keycloak login (demo / demo, second tenant: zweitfirma / demo)
	AUTH_MODE=oidc docker compose up -d --build
	@echo "App: http://localhost:8090 (demo / demo) · Mail: http://localhost:8025 · Keycloak: http://localhost:8081 (admin / admin)"

up-nrw: ## Demo stack plus real notices from the vergabe.NRW open-data exports (needs internet)
	INGEST_SOURCES=fixtures,vergabe-nrw docker compose up -d --build

up-all: ## Full stack plus Grafana LGTM for traces/metrics/logs at http://localhost:3000
	OTEL_ENABLED=true docker compose --profile observability up -d --build

up-sources: ## Demo stack plus local S3 (Versity gateway), SMB (Samba) and NFS (Ganesha) serving dev/sources, seeded with the library fixtures
	mkdir -p dev/sources/Nachweise
	cp -n fixtures/library/* dev/sources/Nachweise/ 2>/dev/null || true
	docker compose --profile sources up -d --build
	@echo "App: http://localhost:8090 · Put files into dev/sources/ and they show up in all three:"
	@echo "  S3:  endpoint http://s3:7070, bucket firma, folder Nachweise, key tender / tender-local-only"
	@echo "  SMB: host samba, share docs, folder Nachweise, user tender / tender"
	@echo "  NFS: host nfs, export /docs, folder Nachweise (copied in every 20 s)"

down:
	docker compose --profile observability --profile sources down

reset: ## Drop all local data
	docker compose --profile observability --profile sources down -v

logs:
	docker compose logs -f api worker sidecar

generate: ## Regenerate server and client code from api/openapi.yaml
	go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen -config internal/api/cfg.yaml api/openapi.yaml
	cd web && npm run generate

test: test-go test-sidecar test-web

test-go:
	go vet ./...
	go test -p 1 ./...

test-sources: ## Connector tests against the local S3, SMB and NFS containers (make up-sources first)
	S3_TEST_ENDPOINT=http://localhost:7070 SMB_TEST_ADDR=localhost:4445 NFS_TEST_ADDR=localhost:2049 \
		go test -run 'AgainstRealServer' -count=1 -v ./internal/connectors/

test-browser: ## Playwright clicks through the app in a real browser, on a throwaway stack with the mock AI (needs only Docker)
	$(E2E) up -d --build --wait api worker mailpit
	$(E2E) run --rm e2e; status=$$?; $(E2E) down -v; exit $$status

test-docker: ## Go, sidecar and web tests inside the tools container (needs only Docker)
	docker compose up -d --wait postgres
	$(TOOLS) sh -c 'go vet ./... && go test -p 1 ./... && cd sidecar && python3 -m pytest -q'
	docker run --rm -v "$$PWD/web:/web" -w /web node:22-alpine sh -c 'npm ci --no-audit --no-fund && npm test && npm run typecheck'

tools-shell: ## Shell with Go, Python and the test tools, the repo mounted at /src
	$(TOOLS) bash

test-e2e: ## Go end-to-end test against Postgres (start it with `docker compose up -d postgres`)
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./internal/httpapi/ -run TestEndToEnd -count=1 -v

test-live-nrw: ## Download all six vergabe.NRW exports and check the parser against today's real data
	go test -tags live -run TestNRWLive -count=1 -v ./internal/ingest/

test-sidecar:
	cd sidecar && python3 -m pytest -q

test-web:
	cd web && npm test && npm run typecheck

coverage: ## Changed-line coverage, mutation testing and the test guard, as CI runs them on pull requests
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" scripts/coverage-gate.sh go
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" scripts/coverage-gate.sh mutation
	scripts/coverage-gate.sh sidecar
	scripts/coverage-gate.sh web
	scripts/test-guard.sh

fixtures: ## Re-render fixture PDFs from their .txt sources
	$(TOOLS) python3 scripts/make_fixture_pdf.py

eval-data: ## Generate the fictional Brandschutz firm (MUSTER), its 15 documents, 3 tenders and the ground truth
	$(TOOLS) python3 scripts/eval/generate.py

eval: eval-data ## Score the whole flow on a throwaway DB (report in build/eval/reports)
	docker compose up -d --build --wait postgres sidecar
	$(TOOLS) go run ./cmd/evalflow

eval-up: eval-data ## Start the stack with only the fictional firm and load it, to click through the flow (run `make reset` first)
	SEED_DEMO=false FIXTURES_DIR=/app/fixtures/eval/brandschutz/notices docker compose up -d --build --wait
	$(TOOLS) go run ./cmd/evalflow -url http://api:8090 -tenant demo
	@echo "Open http://localhost:8090 and follow docs/eval/README.md"
