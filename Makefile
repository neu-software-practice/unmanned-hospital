COMPOSE = docker compose $(foreach file,$(wildcard deploy/.env.local deploy/.env.local.triage deploy/.env),--env-file $(file)) -f deploy/docker-compose.yml -f deploy/docker-compose.exam.yml -f deploy/docker-compose.navigation-voice.yml

.PHONY: generate build test lint migrate seed warmup up observability-up down smoke load chaos
generate:
	GOBIN=$(CURDIR)/bin go install github.com/cloudwego/kitex/tool/cmd/kitex@v0.16.4
	@set -e; for file in idl/*.thrift; do \
		bin/kitex -module $(shell go list -m) -I idl "$$file"; \
	done

build:

ifeq ($(OS),Windows_NT)
	@powershell -NoProfile -ExecutionPolicy Bypass -File deploy/build.ps1

else
	GOOS=linux CGO_ENABLED=0 go build -tags timetzdata -o bin/ ./cmd/...
endif

test:
	go test -race ./...

lint:
	golangci-lint run ./...
	golangci-lint run --build-tags=integration ./test ./service/pharmacy/biz ./service/billing/handler ./service/record/handler ./service/medicalrecordassistant/dal ./service/medicalrecordagent/dal

migrate:
ifeq ($(OS),Windows_NT)
	powershell -NoProfile -ExecutionPolicy Bypass -File deploy/migrate.ps1
else
	$(COMPOSE) exec -T mysql sh -ec 'MYSQL_PWD="$$MYSQL_ROOT_PASSWORD" mysql -uroot hospital_triage' < deploy/migrate-online-exams.sql
	@set -e; \
	for f in migrations/pharmacy/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-pharmacy-local mysql mysql -upharmacy hospital_pharmacy < "$$f"; \
	done; \
	for f in migrations/billing/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-billing-local mysql mysql -ubilling hospital_billing < "$$f"; \
	done; \
	for f in migrations/record/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-record-local mysql mysql -urecord hospital_record < "$$f"; \
	done; \
	bash deploy/migrate-medicalrecordassistant-db.sh; \
	for f in migrations/medicalrecordassistant/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-medicalrecordassistant-local mysql mysql --default-character-set=utf8mb4 -umedicalrecordassistant hospital_medicalrecordassistant < "$$f"; \
	done; \
	for f in migrations/medicalrecordagent/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-medicalrecordagent-local mysql mysql --default-character-set=utf8mb4 -umedicalrecordagent hospital_medicalrecordagent < "$$f"; \
	done
endif

seed: export GOOS := linux
seed: build

ifeq ($(OS),Windows_NT)
	@powershell -NoProfile -ExecutionPolicy Bypass -File deploy/seed.ps1

else
	$(COMPOSE) run --rm -T --no-deps pharmacy /app/seed-drugs
	$(COMPOSE) run --rm -T --no-deps billing /app/seed-billing
	$(COMPOSE) run --rm -T --no-deps record /app/seed-records
	$(COMPOSE) run --rm -T --no-deps medicalrecordassistant /app/seed-medicalrecordassistant
endif

warmup:
ifeq ($(OS),Windows_NT)
	@powershell -NoProfile -ExecutionPolicy Bypass -File deploy/up.ps1 -WarmupOnly
else
	$(COMPOSE) exec -T gateway sh -ec 'wget -qO- --post-data="" --header="Authorization: Bearer $$ADMIN_TOKEN" http://127.0.0.1:8090/admin/cache/warmup'
endif

# Generate development credentials once. Explicit values in deploy/.env take priority.
deploy/.env.local:
	@set -eu; tmp=$$(mktemp "$@.XXXXXX"); trap 'rm -f "$$tmp"' EXIT; \
	jwt=$$(openssl rand -hex 32); admin=$$(openssl rand -hex 32); \
	printf 'LOCAL_JWT_SECRET=%s\nLOCAL_ADMIN_TOKEN=%s\n' "$$jwt" "$$admin" > "$$tmp"; mv "$$tmp" "$@"

deploy/.env.local.triage:
	@set -eu; tmp=$$(mktemp "$@.XXXXXX"); trap 'rm -f "$$tmp"' EXIT; \
	token=$$(openssl rand -hex 32); \
	printf 'LOCAL_TRIAGE_INTERNAL_TOKEN=%s\n' "$$token" > "$$tmp"; mv "$$tmp" "$@"

ifeq ($(OS),Windows_NT)
up:
	@powershell -NoProfile -ExecutionPolicy Bypass -File deploy/up.ps1
else
up: deploy/.env.local deploy/.env.local.triage
	$(COMPOSE) up -d --wait --remove-orphans mysql redis kafka
	$(COMPOSE) exec -T mysql sh -ec 'MYSQL_PWD="$$MYSQL_ROOT_PASSWORD" mysql -uroot' < deploy/init.sql
	$(COMPOSE) exec -T mysql sh -ec 'MYSQL_PWD="$$MYSQL_ROOT_PASSWORD" mysql -uroot' < deploy/init-ai-triage.sql
	$(COMPOSE) exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic consult.events --partitions 3 --replication-factor 1
	$(COMPOSE) exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic consult.events.dlq --partitions 3 --replication-factor 1
	$(COMPOSE) exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic inpatient.events --partitions 3 --replication-factor 1
	$(COMPOSE) exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic inpatient.events.dlq --partitions 3 --replication-factor 1
	+$(MAKE) migrate
	+$(MAKE) seed
	$(COMPOSE) --profile medicine-ocr up -d --build --force-recreate --wait --remove-orphans gateway consult pharmacy billing record medicalrecordassistant medicalrecordagent pay-mock medicine-ocr ai-triage exam-scheduling
	+$(MAKE) warmup

endif

observability-up: deploy/.env.local deploy/.env.local.triage
	$(COMPOSE) --profile observability up -d --wait prometheus jaeger

down:
	$(COMPOSE) --profile observability down

smoke: warmup
	@set -e; address=$$($(COMPOSE) port gateway 8080); \
	pay_address=$$($(COMPOSE) port pay-mock 9080); \
	GATEWAY_PORT=$${address##*:} PAY_MOCK_PORT=$${pay_address##*:} \
	go test -tags=integration -count=1 -v ./test

load:
	bash test/load/run.sh

chaos:
	bash test/chaos/run.sh
