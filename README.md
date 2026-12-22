# gorest-grid

A REST API, written in Go, for reservations with **temporary inventory holds**.

A client places a hold on limited inventory (seats, appointment times, rental units), has a short window to confirm it, and loses it automatically if it does not. The service guarantees that inventory is never oversold, however many requests compete for it.

> **Status: core complete (milestone M3).** Slots, holds, reservations, idempotency and expiry work and are covered by concurrency tests. Metrics, end-to-end and load tests are still pending. See the [task plan](docs/07-tasks.md).

## Core flow

```
POST /v1/slots/{slotId}/holds   -> hold (active, expires in 5 min by default)
POST /v1/holds/{holdId}/confirm -> reservation (confirmed)
DELETE /v1/holds/{holdId}       -> units returned immediately
(no action)                     -> hold expires, units returned
```

## Run locally

Requires Docker.

```bash
make up                              # PostgreSQL, migrations, API on localhost:8080
curl localhost:8080/readyz
make down
```

Docker Compose accepts two **development keys**, `dev-admin-key` and `dev-client-key`. They are public: set your own `GOREST_API_KEYS` anywhere else.

```bash
curl -X POST localhost:8080/v1/slots \
  -H 'Authorization: Bearer dev-admin-key' -H 'Content-Type: application/json' \
  -d '{"name":"Section A","capacity":100}'
curl localhost:8080/v1/slots -H 'Authorization: Bearer dev-client-key'

# Hold two units of a slot, then confirm the hold.
curl -X POST localhost:8080/v1/slots/$SLOT_ID/holds \
  -H 'Authorization: Bearer dev-client-key' -H 'Idempotency-Key: order-0001' \
  -H 'Content-Type: application/json' -d '{"quantity":2}'
curl -X POST localhost:8080/v1/holds/$HOLD_ID/confirm -H 'Authorization: Bearer dev-client-key'
```

Set `GOREST_PORT` or `GOREST_DB_PORT` (see [.env.example](.env.example)) if the default ports are taken.

## Develop

Requires Go and Docker.

| Command | Does |
|---|---|
| `make test` | All tests with the race detector |
| `make test-unit` | Tests that need no Docker |
| `make concurrency` | Race tests, 20 times each |
| `make check` | Lint, tests, concurrency, coverage, vulnerability scan, contract validation, image build |

## Documentation

| Document | Contents |
|---|---|
| [Scope](docs/01-scope.md) | Problem, goals, what is in and out |
| [Requirements](docs/02-requirements.md) | Business rules, functional and non-functional requirements |
| [Architecture](docs/03-architecture.md) | Components, layering, decision records |
| [Software design (SDD)](docs/04-design.md) | Data model, state machines, concurrency protocol, errors |
| [API contract](api/openapi.yaml) | OpenAPI 3.1 |
| [Test strategy](docs/05-test-strategy.md) | Levels, tooling, quality gates |
| [Test cases](docs/06-test-cases.md) | Cases and requirement traceability |
| [Tasks](docs/07-tasks.md) | Milestones and ordered work items |

## Stack

Go 1.27 (1.27.5 or later), `net/http`, PostgreSQL 18, `pgx`, `goose`, `testcontainers-go`, k6, Docker Compose.
