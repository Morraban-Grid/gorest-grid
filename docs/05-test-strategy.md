# Test strategy

Tests are written with, or before, the code they cover. A task is done only when its test cases pass.

## Levels

| Level | Target | Tools | Database |
|---|---|---|---|
| Unit | `domain`, `service`, validation | `testing`, table-driven, fake store and clock | none |
| Integration | `store/postgres`: queries, constraints, locking | `testcontainers-go` | real PostgreSQL |
| API / contract | handlers against `openapi.yaml` | `httptest`, `kin-openapi` | real PostgreSQL |
| Concurrency | races on shared inventory | goroutines released by a start barrier | real PostgreSQL |
| End to end | built container through Docker Compose | Go test client | real PostgreSQL |
| Load | NFR-02, NFR-03 | k6 | real PostgreSQL |

SQL locking behavior is never tested against a mock or SQLite.

## Rules

- **Time:** tests inject a controllable clock; no `sleep` to wait for expiry.
- **Invariant check:** after every integration, concurrency and end-to-end test, a shared helper asserts that `held` and `confirmed` match the sums of the underlying rows and do not exceed `capacity`.
- **Concurrency:** repeated with `-count=20` (`make concurrency`) and run with `-race`. Passing once proves little.
- **Two instances:** concurrency tests use two server instances with separate connection pools.
- **Proof the tests can fail:** during development, remove the `FOR UPDATE` clause once and confirm the oversell test fails. Done for M3: without it, the per-client limit was exceeded and the table constraint turned oversells into 500 errors.

## Quality gates

`make check` runs on the developer machine before every push to `main`. There is no hosted CI.


`gofmt` and `golangci-lint`, `go test -race ./...`, coverage thresholds (NFR-10), `govulncheck`, OpenAPI validation, container build (`make image`), end to end (`make e2e`). Load tests run on demand, not on every push.
