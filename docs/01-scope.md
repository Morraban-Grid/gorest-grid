# Scope

## Problem

When many buyers compete for limited inventory, a naive "read availability, then write" implementation sells the same unit twice. Real products also need a grace period: a buyer picks a seat, then pays. During that period the unit must be unavailable to others, and it must come back if the buyer walks away.

This pattern appears in event ticketing, medical appointments and rentals.

## Goal

Provide a small, production-shaped REST API that solves temporary inventory holds correctly under concurrency, and prove it with tests.

## Domain model in one paragraph

A **slot** is a pool of identical units with a fixed capacity (a concert section, a 10:00 appointment, the kayaks available on one day). A **hold** takes units from a slot for a limited time. Confirming a hold turns it into a **reservation**.

| Use case | Slot | Capacity |
|---|---|---|
| Ticketing | One event section | Number of seats in the section |
| Appointments | One practitioner at one time | 1 |
| Rentals | One equipment type on one day | Units owned |

## In scope (v1)

- Slot management: create, read, list, resize, open and close.
- Holds: create, read, confirm, release, expire.
- Reservations: read, cancel.
- Idempotent hold creation.
- Per-client limit of units on a slot.
- API key authentication with `admin` and `client` roles.
- Health checks, structured logs, Prometheus metrics.
- Local execution and quality checks with Docker Compose and `make check`.

## Out of scope (v1)

- Payments, pricing, invoicing.
- Assigned seating (choosing seat A-12). Units in a slot are interchangeable.
- Holds spanning several slots atomically (for example a multi-day rental).
- User registration and login, OAuth.
- Notifications, webhooks, message brokers.
- Rate limiting (expected from a gateway in front of the service).
- Web user interface.
- Multi-region deployment.

## Success criteria

1. Zero oversold units in every concurrency test.
2. Every requirement in [02-requirements.md](02-requirements.md) is covered by a passing test.
3. `docker compose up` gives a working API from a fresh clone.

## Assumptions

- A single PostgreSQL primary is the source of truth.
- Callers are trusted backends holding an API key; end users never call the API directly.
