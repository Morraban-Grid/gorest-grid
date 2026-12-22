# Tasks

Each task includes its tests. Done means: listed cases pass, lint is clean, docs match behavior.

## M0: Specification

- [x] T-00 Scope, requirements, architecture, design, API contract, test plan, tasks

## M1: Foundation

| Task | Description | Depends on | Test cases |
|---|---|---|---|
| [x] T-01 | Go module, layout, Makefile, linter configuration | T-00 | |
| [x] T-02 | Docker Compose with PostgreSQL, Dockerfile, `.env.example` | T-01 | |
| [x] T-03 | Local quality gate (`make check`) | T-01 | |
| [x] T-04 | Configuration, logging, server with graceful shutdown, `/healthz` | T-01 | TC-68 |
| [x] T-05 | Migrations, `migrate` command, `/readyz` | T-02, T-04 | TC-66 |

## M2: Slots

| Task | Description | Depends on | Test cases |
|---|---|---|---|
| [x] T-06 | Authentication, roles, problem responses, body limits | T-04 | TC-60, 61, 63, 64 |
| [x] T-07 | Integration test harness, controllable clock, invariant helper | T-05 | |
| [x] T-08 | Create, read, list slots | T-06, T-07 | TC-01, 02, 03 |

## M3: Holds (core)

| Task | Description | Depends on | Test cases |
|---|---|---|---|
| [x] T-09 | Domain rules and state machines | T-01 | TC-11, 15 |
| [x] T-10 | Locking transaction template and create hold | T-08, T-09 | TC-10, 12, 14, 16-19, 65 |
| [x] T-11 | Idempotency | T-10 | TC-20-24 |
| [x] T-12 | Read, confirm, release | T-10 | TC-30-37, 40 |
| [x] T-13 | Reservations: read, cancel | T-12 | TC-13, 38, 39, 42, 62 |
| [x] T-14 | Slot update | T-12 | TC-04, 05, 06 |
| [x] T-15 | Sweeper and key cleanup | T-11, T-12 | TC-25, 41 |
| [x] T-16 | Concurrency suite | T-11, T-13, T-15 | TC-50-57 |

## M4: Hardening and release

| Task | Description | Depends on | Test cases |
|---|---|---|---|
| [ ] T-17 | Metrics and log review | T-12 | TC-67 |
| [ ] T-18 | End-to-end suite, including instance kill | T-16, T-17 | TC-58, 72, 73 |
| [ ] T-19 | k6 load tests; record results | T-18 | TC-70, 71 |
| [ ] T-20 | README quickstart and examples, tag v1.0.0 | T-19 | |
