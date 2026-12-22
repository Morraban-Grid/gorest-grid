# Requirements

Priority: **M** must, **S** should.

## Business rules

| ID | Rule |
|---|---|
| BR-01 | For every slot, `held + confirmed <= capacity` at all times. |
| BR-02 | A hold is valid while `now < expires_at`. At `expires_at` it is expired. |
| BR-03 | Units of an expired hold are available to the next request immediately, whether or not background cleanup has run. |
| BR-04 | A hold produces at most one reservation. |
| BR-05 | A client's live holds plus confirmed reservations on a slot never exceed the slot's `max_per_client`. |
| BR-06 | A closed slot accepts no new holds. Existing holds can still be confirmed. |
| BR-07 | If a slot has `starts_at`, no hold outlives it, no hold is created at or after it, and no reservation is cancelled at or after it. |
| BR-08 | Capacity cannot be reduced below units currently held plus confirmed. |
| BR-09 | A client sees and changes only its own holds and reservations. |

## Functional requirements

| ID | P | Requirement |
|---|---|---|
| FR-01 | M | An admin creates a slot with `name`, `capacity` (1 to 1,000,000), optional `starts_at` and `max_per_client` (default 10). |
| FR-02 | M | Any authenticated caller reads a slot, including `capacity`, `held`, `confirmed` and `available`. |
| FR-03 | S | Any authenticated caller lists slots with cursor pagination and an optional status filter. |
| FR-04 | M | An admin updates a slot's `name`, `capacity` or `status` (BR-08). |
| FR-05 | M | A client creates a hold for `quantity` units with optional `ttl_seconds` (30 to 900, default 300). |
| FR-06 | M | Hold creation fails as a whole if the units are not available; there are no partial holds. |
| FR-07 | M | Hold creation requires an `Idempotency-Key`. Repeating a successful request returns the original response and creates nothing. Keys are kept 24 hours. |
| FR-08 | M | Reusing an `Idempotency-Key` with a different request is rejected. |
| FR-09 | M | A client reads its hold and sees its effective status. |
| FR-10 | M | A client confirms an active hold and receives a reservation. Repeating the confirmation returns the same reservation. |
| FR-11 | M | Confirming an expired or released hold fails with a specific error. |
| FR-12 | M | A client releases a hold. Repeating the release succeeds. A confirmed hold cannot be released. |
| FR-13 | M | Expired holds are marked `expired` in the background. |
| FR-14 | M | A client reads and cancels its reservation; cancelling returns the units. Repeating the cancellation succeeds. |
| FR-15 | M | Every request under `/v1` is authenticated by API key and authorized by role. |
| FR-16 | M | Errors use `application/problem+json` (RFC 9457) with a stable `code`. |
| FR-17 | M | The service exposes `/healthz`, `/readyz` and `/metrics`. |

## Non-functional requirements

Performance figures are targets to verify with load tests, on a developer machine with API and database in Docker. Measured values are in [08-load-results.md](08-load-results.md).

| ID | Category | Requirement |
|---|---|---|
| NFR-01 | Correctness | No violation of BR-01, BR-04 or BR-05 with 1,000 concurrent requests on one slot and at least 2 API instances. |
| NFR-02 | Performance | Hold creation on one hot slot: p99 under 150 ms at 200 requests/s. |
| NFR-03 | Performance | Slot read: p99 under 50 ms at 500 requests/s. |
| NFR-04 | Scalability | API instances are stateless and can be added horizontally. |
| NFR-05 | Reliability | Killing an instance mid-request leaves no inconsistent state. |
| NFR-06 | Reliability | No database deadlocks under the concurrency tests. |
| NFR-07 | Resilience | Database waits are bounded (lock 2 s, statement 5 s); exceeding them returns 503 with `Retry-After`. |
| NFR-08 | Security | API keys are stored only as hashes, compared in constant time and never logged. SQL is always parameterized. Request bodies are limited to 16 KiB. |
| NFR-09 | Observability | JSON logs with request ID; metrics for requests, latency, hold outcomes and expirations. |
| NFR-10 | Maintainability | Line coverage at least 90% for domain and service packages; lint, race detector and vulnerability scan pass in `make check`. |
| NFR-11 | Operability | Configuration by environment variables; graceful shutdown within 15 s; migrations are a separate, explicit command. |
| NFR-12 | Portability | Runs on Linux (amd64, arm64) as a non-root container. |
