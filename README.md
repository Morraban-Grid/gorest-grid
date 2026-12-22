# gorest-grid

A REST API, written in Go, for reservations with **temporary inventory holds**.

A client places a hold on limited inventory (seats, appointment times, rental units), has a short window to confirm it, and loses it automatically if it does not. The service guarantees that inventory is never oversold, however many requests compete for it.

> **Status: v1.0.1.** All planned features are implemented. See the [load test results](docs/08-load-results.md). See the [task plan](docs/07-tasks.md).

## Core flow

```
POST /v1/slots/{slotId}/holds   -> hold (active, expires in 5 min by default)
POST /v1/holds/{holdId}/confirm -> reservation (confirmed)
DELETE /v1/holds/{holdId}       -> units returned immediately
(no action)                     -> hold expires, units returned
```

## Quickstart

Requires Docker; the examples also use `curl` and `jq`.

```bash
git clone https://github.com/Morraban-Grid/gorest-grid.git
cd gorest-grid
make up                              # PostgreSQL, migrations, API on localhost:8080
```

Docker Compose accepts two **development keys**, `dev-admin-key` and `dev-client-key`. They are public: set your own `GOREST_API_KEYS` anywhere else. Set `GOREST_PORT` or `GOREST_DB_PORT` (see [.env.example](.env.example)) if the default ports are taken.

## Example

```bash
API=http://localhost:8080
ADMIN='Authorization: Bearer dev-admin-key'
CLIENT='Authorization: Bearer dev-client-key'
JSON='Content-Type: application/json'

# 1. An admin creates a slot with 100 units.
SLOT=$(curl -s $API/v1/slots -H "$ADMIN" -H "$JSON" \
  -d '{"name":"Section A","capacity":100}' | jq -r .id)

# 2. A client holds two units for two minutes. Retrying with the same
#    Idempotency-Key returns this hold again instead of creating another.
HOLD=$(curl -s $API/v1/slots/$SLOT/holds -H "$CLIENT" -H "$JSON" \
  -H 'Idempotency-Key: order-0001' -d '{"quantity":2,"ttl_seconds":120}' | jq -r .id)

# 3. The client confirms before the hold expires.
RESERVATION=$(curl -s -X POST $API/v1/holds/$HOLD/confirm -H "$CLIENT" | jq -r .id)
curl -s $API/v1/slots/$SLOT -H "$CLIENT" | jq '{capacity, held, confirmed, available}'

# 4. Cancelling returns the units.
curl -s -X DELETE $API/v1/reservations/$RESERVATION -H "$CLIENT"
curl -s $API/v1/slots/$SLOT -H "$CLIENT" | jq .available
```

Errors are `application/problem+json` with a stable `code`, for example `insufficient_capacity` or `hold_expired`. The full list is in the [design](docs/04-design.md#errors).

```bash
make down
```

## Develop

Requires Go and Docker.

| Command | Does |
|---|---|
| `make test` | All tests with the race detector |
| `make test-unit` | Tests that need no Docker |
| `make concurrency` | Race tests, 20 times each |
| `make e2e` | End-to-end tests against containers |
| `make load` | k6 load tests |
| `make check` | Everything except load: lint, tests, concurrency, coverage, vulnerabilities, contract, image, end to end |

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
| [Load results](docs/08-load-results.md) | Measured latency |

## Stack

Go 1.27 (1.27.5 or later), `net/http`, PostgreSQL 18, `pgx`, `goose`, `testcontainers-go`, k6, Docker Compose.

## License

[MIT](LICENSE)
