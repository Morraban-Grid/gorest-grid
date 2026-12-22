# Architecture

## Context

```mermaid
flowchart LR
    C[Client backend] -->|HTTPS + API key| A[gorest-grid API, N instances]
    O[Operator] -->|admin API key| A
    A -->|SQL| P[(PostgreSQL)]
    M[Prometheus] -->|/metrics| A
```

TLS terminates at a proxy in front of the service.

## Layers

```mermaid
flowchart TD
    H[httpapi: routing, auth, validation, problem responses] --> S[service: use cases]
    W[sweeper: background expiry] --> S
    S --> D[domain: types, rules, state transitions]
    S --> R[store port]
    PG[store/postgres: transactions, queries, migrations] -.implements.-> R
```

Dependencies point inward. `domain` imports only the standard library and does no I/O.

## Layout

```
cmd/gorest-grid/          main: serve | migrate
internal/config/
internal/auth/             API keys and roles
internal/testsupport/      test-only helpers
internal/domain/
internal/service/
internal/store/postgres/  includes migrations/
internal/httpapi/
internal/sweeper/
internal/metrics/          Prometheus collectors
api/openapi.yaml
test/                     end-to-end tests
load/                     k6 scripts
scripts/                  coverage gate, load runner
```

## Decision records

### ADR-001: PostgreSQL is the only stateful component

**Context.** Holds need atomic counting and expiry. Redis TTLs are a common choice.
**Decision.** Keep everything in PostgreSQL.
**Why.** A second store means keeping counters consistent across two systems, which is the bug this project exists to avoid.
**Trade-off.** Throughput on one slot is bounded by how fast one row lock can be cycled.

### ADR-002: Pessimistic locking on the slot row

**Context.** Alternatives are optimistic versioning with retries, or `SERIALIZABLE` isolation.
**Decision.** Every state change runs in a `READ COMMITTED` transaction that first locks its slot with `SELECT ... FOR UPDATE`.
**Why.** Contention is the normal case here, so optimistic retries would thrash. One lock per transaction is easy to reason about and cannot deadlock with itself.
**Trade-off.** Requests for one slot are serialized, including rejections on a sold-out slot. Different slots do not block each other.

### ADR-003: Expiry is evaluated on read and write; the sweeper is only cleanup

**Context.** If correctness depends on a timer, a late or stopped timer leaves units stuck.
**Decision.** Writers expire overdue holds of the locked slot before acting. Readers compute effective values. A sweeper persists expirations for slots nobody touches.
**Why.** BR-03 holds even with the sweeper switched off.
**Trade-off.** Availability queries must account for overdue rows (covered by a partial index).

### ADR-004: The database clock is authoritative

**Decision.** Time comes from `clock_timestamp()`, read after the slot lock is acquired.
**Why.** Instance clocks drift, and `now()` returns the transaction start, which is stale after waiting for a lock. The time source is injectable so tests can control it.

### ADR-005: Standard library HTTP, hand-written SQL

**Decision.** `net/http` with `ServeMux` patterns and `pgx`. No web framework, no ORM.
**Why.** The locking and SQL are the substance of the project and should be visible.

### ADR-006: Contract first

**Decision.** `api/openapi.yaml` is the source of truth; tests validate responses against it.
