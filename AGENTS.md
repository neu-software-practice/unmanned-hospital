# Repository Engineering Rules

All contributors and coding agents working in this repository MUST obey the following hard rules:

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
- Before committing, run `make lint` (`golangci-lint`) and `go test ./...` (and `cd frontend && npm test` for UI changes).
