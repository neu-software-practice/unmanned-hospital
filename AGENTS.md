# Repository Engineering Rules

All contributors and coding agents working in this repository MUST obey the following hard rules:

## 0. Backend-Only Delivery & API-First Boundary
- This repository is a **backend-only project**. Its deliverables are services, the gateway, database migrations, internal RPC/events, tests, deployment configuration, and public API contracts.
- The formal frontend is developed in a separate repository and communicates with this project only through HTTP APIs. The root `frontend/` directory and client flow documents are reference/smoke material, not formal frontend deliverables.
- The machine-readable public API SSOT is `docs/api/openapi.yaml`; the human integration guide is `docs/api/README.md`. Internal RPC/Kafka contracts remain in `docs/cross-service-interface-spec.md`.
- Change contracts before implementation. Any public API change MUST update `docs/api/openapi.yaml`, the affected module documentation, gateway/downstream code, and tests in the same pull request.
- Never expose internal Kitex RPC, database schemas, Kafka topics, shared service tokens, or process-local state to the formal frontend.
- All contributors MUST follow [docs/standards/backend-development.md](docs/standards/backend-development.md).

## Case Assistant Module Boundary
- The Chinese module name is **病例助手**; the technical service identifier is `caseassistant`.
- Its owned directories are `cmd/caseassistant/`, `service/caseassistant/`, `idl/caseassistant.thrift`, `kitex_gen/caseassistant/`, and (when persistence is added) `migrations/caseassistant/`.
- It may own assistant sessions, references, summaries, and derived state only. Original patient records remain owned by `record`; outpatient records remain owned by `ai-triage`.
- Never read another service's database. Call the owning service through a registered RPC/internal API.
- Module implementation rules live in [docs/modules/case-assistant.md](docs/modules/case-assistant.md).

## 1. Short Database Transactions Only — Zero Network I/O Inside Transactions
- **Never** perform any network call (Kitex RPC, HTTP request, Redis command, Kafka publish, or external API call) while holding an open MySQL transaction (`*sql.Tx` / `*sqlx.Tx`, or inside `transact` / `withOrder` / `finish` / `writeTx` callbacks).
- Keep database transactions strictly local and short (row lock -> validate -> local SQL mutation -> commit).
- Coordinate multi-step workflows across services using lease/intermediate states (e.g., `PAYING`, `REFUNDING`), idempotent downstream calls outside transactions, transactional outbox (`outbox_events` written in-tx, synced after `Commit()`), and short fencing commit transactions.
- This rule is enforced automatically by `test/short_tx_test.go` (`TestNoNetworkCallsInsideDBTransactions`) and runtime assertions in `service/billing/handler/handler_test.go`.

## 2. Kafka Consumer Reliability & Dead-Letter Queue (DLQ)
- Never allow a poison-pill / malformed event to stall a Kafka partition indefinitely.
- Non-retryable errors (`contract.ErrNonRetryable` or malformed JSON) go immediately to `consult.events.dlq` (`contract.ConsultDLQTopic`); transient handler failures retry up to the bounded retry limit before routing to `consult.events.dlq`.
- Never commit an offset unless handling succeeded OR the DLQ publish succeeded.
- Every DLQ event MUST emit an `ALERT [KAFKA_DLQ]` log and increment `hospital_kafka_dlq_total` for Prometheus alerting (`deploy/alerts.yml`).

## 3. Contract & Static Analysis Gates
- Do not modify frozen `idl/*.thrift` files without updating `docs/cross-service-interface-spec.md` and regenerating `kitex_gen/` (`test/idl_test.go` enforces sync).
- Before committing, run `make lint` (`golangci-lint`) and `go test -race -count=1 ./...`. Only run frontend checks when the task explicitly changes reference/smoke client behavior.
