COMPOSE := docker compose -f deploy/docker-compose.yml
ADMIN_TOKEN ?= hospital-admin-local-dev

.PHONY: generate build test migrate seed warmup up down smoke
generate:
	GOBIN=$(CURDIR)/bin go install github.com/cloudwego/kitex/tool/cmd/kitex@v0.16.4
	@set -e; for file in idl/*.thrift; do \
		bin/kitex -module $(shell go list -m) -I idl "$$file"; \
	done

build:
	CGO_ENABLED=0 go build -o bin/ ./cmd/...

test:
	go test -race ./...

migrate:
	@set -e; \
	for f in migrations/pharmacy/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-pharmacy-local mysql mysql -upharmacy hospital_pharmacy < "$$f"; \
	done; \
	for f in migrations/billing/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-billing-local mysql mysql -ubilling hospital_billing < "$$f"; \
	done; \
	for f in migrations/record/*.up.sql; do \
		$(COMPOSE) exec -T -e MYSQL_PWD=hospital-record-local mysql mysql -urecord hospital_record < "$$f"; \
	done

seed: build
	bin/seed-drugs
	bin/seed-billing
	bin/seed-records

warmup:
	curl -fsS -X POST -H "Authorization: Bearer $(ADMIN_TOKEN)" http://127.0.0.1:8090/admin/cache/warmup && echo

up: export GOOS := linux
up: build
	$(COMPOSE) up -d --wait mysql redis kafka prometheus jaeger
	$(COMPOSE) exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic consult.events --partitions 3 --replication-factor 1
	$(MAKE) migrate
	$(MAKE) seed
	$(COMPOSE) up -d --force-recreate --wait gateway consult pharmacy billing record pay-mock
	$(MAKE) warmup

down:
	$(COMPOSE) down

smoke:
	go test -tags=integration -count=1 -v ./test
