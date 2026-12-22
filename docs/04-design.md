# Software Design Document (SDD)

The HTTP contract is in [api/openapi.yaml](../api/openapi.yaml). This document covers behavior and storage.

## Data model

```mermaid
erDiagram
    SLOTS ||--o{ HOLDS : has
    SLOTS ||--o{ RESERVATIONS : has
    HOLDS ||--o| RESERVATIONS : becomes
```

| Table | Columns | Constraints and indexes |
|---|---|---|
| `slots` | `id uuid`, `name text`, `capacity int`, `held int`, `confirmed int`, `max_per_client int`, `status text`, `starts_at timestamptz null`, `created_at`, `updated_at` | PK `id`; `CHECK (held >= 0 AND confirmed >= 0 AND held + confirmed <= capacity)`; status in `open`, `closed` |
| `holds` | `id uuid`, `slot_id uuid`, `client_id text`, `quantity int`, `status text`, `expires_at`, `created_at`, `updated_at` | PK `id`; FK `slot_id`; `quantity > 0`; index `(slot_id, expires_at) WHERE status = 'active'`; index `(slot_id, client_id)` |
| `reservations` | `id uuid`, `hold_id uuid`, `slot_id uuid`, `client_id text`, `quantity int`, `status text`, `created_at`, `cancelled_at null` | PK `id`; `UNIQUE (hold_id)`; index `(slot_id, client_id)` |
| `idempotency_keys` | `client_id text`, `key text`, `request_hash bytea`, `status_code int null`, `response jsonb null`, `created_at` | PK `(client_id, key)`; index `created_at` |

IDs are UUIDv7.

### Invariants

- `slots.held` = sum of `quantity` of holds stored as `active` (overdue ones included).
- `slots.confirmed` = sum of `quantity` of reservations stored as `confirmed`.
- `available` = `capacity - confirmed - held + overdue`, where `overdue` is the quantity of `active` holds with `expires_at <= now`.

Reads report effective values: `held` excludes overdue holds, and an overdue hold is shown as `expired`.

## State machines

```mermaid
stateDiagram-v2
    [*] --> active
    active --> confirmed: confirm, before expires_at
    active --> released: release
    active --> expired: expires_at reached
```

```mermaid
stateDiagram-v2
    [*] --> confirmed
    confirmed --> cancelled: cancel
```

### Outcome per current state

| Operation | `active` | `confirmed` | `released` | `expired` |
|---|---|---|---|---|
| Confirm hold | 200, reservation | 200, same reservation | 409 `hold_released` | 410 `hold_expired` |
| Release hold | 204 | 409 `hold_confirmed` | 204 | 204 |

Confirming a hold whose reservation was later cancelled returns that reservation with status `cancelled`.

## Concurrency protocol

All state changes follow one template:

```
BEGIN                                            -- READ COMMITTED
  1. (create hold only) claim the idempotency key
  2. SELECT ... FROM slots WHERE id = $slot FOR UPDATE
  3. now := clock_timestamp()
  4. mark this slot's overdue holds expired; subtract them from held
  5. check rules, apply the change, update counters
COMMIT
```

A business error rolls the whole transaction back, including step 4. That is safe because reads and later writers treat overdue holds as expired anyway.

**Why there are no deadlocks.** A transaction locks at most one slot row, and holds and reservations are modified only under their slot's lock. The only other wait, on an idempotency key, happens before any slot lock is taken.

For confirm, release and cancel, the service first reads the row's `slot_id` (immutable) and checks ownership, then locks the slot and re-reads the row.

### Create hold

1. `INSERT INTO idempotency_keys ... ON CONFLICT DO NOTHING`. A concurrent request with the same key blocks here until the first one finishes.
2. If nothing was inserted: compare `request_hash` (method, path, body with defaults applied). Equal: replay the stored response with header `Idempotent-Replayed: true`. Different: 422 `idempotency_key_reused`.
3. Lock the slot, read the time, expire overdue holds.
4. Reject in this order: slot missing (404), closed (`slot_closed`), started (`slot_started`), client limit (`client_limit_exceeded`), not enough units (`insufficient_capacity`).
5. Insert the hold with `expires_at = min(now + ttl, starts_at)`, add to `held`, store the response under the key.

Only successful responses are stored. A failed attempt rolls back and can be retried with the same key.

A replay returns the response as it was first sent, even if the hold has changed since. `GET /v1/holds/{id}` gives the current state.

### Sweeper

Every `GOREST_SWEEP_INTERVAL` (default 1 s) it picks up to 100 slots with overdue holds. For each, in its own transaction, it locks the slot with `FOR UPDATE SKIP LOCKED` and applies step 4. Several instances can run it safely. It also deletes idempotency keys older than 24 hours.

### Database limits

`lock_timeout` is 2 s and `statement_timeout` 5 s; hitting either returns 503. `idle_in_transaction_session_timeout` is also 5 s, so that an instance that disappears cannot keep a slot locked.

## Authentication

`Authorization: Bearer <key>`. Keys are configured as `GOREST_API_KEYS=<client_id>:<role>:<sha256 hex>,...`. Keys must be randomly generated (at least 32 bytes), which is why an unsalted fast hash is acceptable.

A path ID that is not a UUID returns 400 `invalid_request`.

Another client's hold or reservation returns 404, not 403, so IDs cannot be probed.

## Errors

| HTTP | `code` |
|---|---|
| 400 | `invalid_request` |
| 401 | `unauthorized` |
| 403 | `forbidden` |
| 404 | `not_found` |
| 405 | `method_not_allowed` |
| 409 | `insufficient_capacity`, `client_limit_exceeded`, `slot_closed`, `slot_started`, `hold_released`, `hold_confirmed`, `capacity_conflict` |
| 410 | `hold_expired` |
| 413 | `payload_too_large` |
| 415 | `unsupported_media_type` |
| 422 | `idempotency_key_reused` |
| 500 | `internal_error` |
| 503 | `unavailable` |

## Configuration

| Variable | Default |
|---|---|
| `GOREST_DATABASE_URL` | required |
| `GOREST_API_KEYS` | required by `serve` |
| `GOREST_HTTP_ADDR` | `:8080` |
| `GOREST_SWEEP_INTERVAL` | `1s` |
| `GOREST_LOG_LEVEL` | `info` |

## Observability

| Metric | Labels | Meaning |
|---|---|---|
| `http_requests_total` | `method`, `route`, `status` | Requests served |
| `http_request_duration_seconds` | `method`, `route` | Latency histogram |
| `holds_total` | `outcome` | Hold creation attempts that reached the use case: `created`, `replayed` or the error code |
| `holds_expired_total` | | Holds this instance marked expired |
| `db_pool_connections` | `state` | Connection pool |

`route` is the route pattern, or `unmatched`, so callers cannot create new series. `/metrics` has no authentication and is meant for an internal network.
 `/healthz` reports the process is up; `/readyz` also checks the database and schema version.
