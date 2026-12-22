# gorest-grid

A REST API, written in Go, for reservations with **temporary inventory holds**.

A client places a hold on limited inventory (seats, appointment times, rental units), has a short window to confirm it, and loses it automatically if it does not. The service guarantees that inventory is never oversold, however many requests compete for it.

> **Status: specification phase.** No application code exists yet. See the [task plan](docs/07-tasks.md).

## Core flow

```
POST /v1/slots/{slotId}/holds   -> hold (active, expires in 5 min by default)
POST /v1/holds/{holdId}/confirm -> reservation (confirmed)
DELETE /v1/holds/{holdId}       -> units returned immediately
(no action)                     -> hold expires, units returned
```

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

## Planned stack

Go 1.27, `net/http`, PostgreSQL 18, `pgx`, `goose`, `testcontainers-go`, k6, Docker Compose.
