COMPOSE := docker compose -f deploy/docker-compose.yml

.PHONY: generate build test up down smoke
generate:
	GOBIN=$(CURDIR)/bin go install github.com/cloudwego/kitex/tool/cmd/kitex@v0.16.4
	@set -e; for file in idl/*.thrift; do \
		bin/kitex -module $(shell go list -m) -I idl "$$file"; \
	done

build:
	CGO_ENABLED=0 go build -o bin/ ./cmd/...

test:
	go test ./...

up: export GOOS := linux
up: build
	$(COMPOSE) up -d --wait mysql redis kafka prometheus jaeger
	$(COMPOSE) exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists --topic consult.events --partitions 3 --replication-factor 1
	$(COMPOSE) up -d --force-recreate --wait gateway consult pharmacy billing record pay-mock

down:
	$(COMPOSE) down

smoke:
	go test -tags=integration -count=1 -v ./test
