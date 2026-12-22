# Test cases

Levels: U unit, I integration, A API, C concurrency, E end to end, L load, R review or build check.

Unless stated otherwise, the slot is open, has capacity 10 and `max_per_client` 10.

## Slots

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-01 | A | Admin creates a valid slot | 201; `available` = 10 |
| TC-02 | U/A | Create with capacity 0, 1,000,001, empty name, unknown field | 400 `invalid_request` |
| TC-03 | A | List 25 slots with page size 10, filtered by status | 3 pages, no duplicates or gaps |
| TC-04 | I | Reduce capacity below held + confirmed | 409 `capacity_conflict`; unchanged |
| TC-05 | I | Reduce capacity when the excess is only overdue holds | 200 |
| TC-06 | A | Read a slot with an overdue, unswept hold | `held` excludes it; `available` includes it |

## Holds

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-10 | A | Hold 3 units | 201, `active`, `expires_at` = now + 300 s; `available` = 7 |
| TC-11 | U/A | `quantity` 0 or negative; `ttl_seconds` 29 or 901 | 400 |
| TC-12 | I | Hold 11 of 10 (`max_per_client` 20) | 409 `insufficient_capacity`; nothing changes |
| TC-13 | I | Client holds 6, confirms, then requests 5 more | 409 `client_limit_exceeded` |
| TC-14 | I | Hold on a closed slot | 409 `slot_closed` |
| TC-15 | U/I | `starts_at` in 60 s, default TTL | `expires_at` = `starts_at` |
| TC-16 | I | Hold at exactly `starts_at` | 409 `slot_started` |
| TC-17 | I | Slot full of holds; clock reaches `expires_at`; sweeper off; new hold | 201 |
| TC-18 | I | Same, one microsecond before `expires_at` | 409 `insufficient_capacity` |
| TC-19 | A | Hold on a non-existent slot | 404 |

## Idempotency

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-20 | A | Missing `Idempotency-Key` | 400 |
| TC-21 | A | Same key and body twice | Same response, replay header, one hold |
| TC-22 | A | Same key, different quantity or slot | 422 `idempotency_key_reused` |
| TC-23 | A | Two clients use the same key | Two independent holds |
| TC-24 | I | Attempt fails with 409, capacity is freed, retry with same key | 201 |
| TC-25 | I | Key older than 24 h after a sweep | Treated as new |

## Confirm, release, cancel

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-30 | A | Confirm an active hold | 200; reservation `confirmed`; units move from `held` to `confirmed` |
| TC-31 | A | Confirm twice | Same reservation both times |
| TC-32 | I | Confirm at or after `expires_at` | 410 `hold_expired`; no reservation |
| TC-33 | A | Confirm a released hold | 409 `hold_released` |
| TC-34 | I | Close the slot, then confirm an existing hold | 200 |
| TC-35 | A | Release an active hold, then release again | 204 twice; units returned once |
| TC-36 | A | Release a confirmed hold | 409 `hold_confirmed` |
| TC-37 | A | Release an expired hold | 204 |
| TC-38 | A | Cancel a reservation twice | 204 twice; units returned once |
| TC-39 | I | Cancel at or after `starts_at` | 409 `slot_started` |
| TC-40 | A | Read a hold past expiry, sweeper off | `status` = `expired` |
| TC-41 | I | Run the sweeper with overdue and live holds | Only overdue ones expire |
| TC-42 | A | Confirm a hold after its reservation was cancelled | 200; reservation `cancelled`; no units taken |

## Concurrency (two instances)

Slots in this section, and in the load tests, set `max_per_client` equal to `capacity` so the per-client limit does not interfere, except in TC-53 and TC-57.

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-50 | C | 1,000 requests for 1 unit each, capacity 100 | Exactly 100 succeed |
| TC-51 | C | Mixed quantities 1 to 5 competing | Never above capacity |
| TC-52 | C | 50 simultaneous requests with one idempotency key | One hold; identical responses |
| TC-53 | C | One client sends 100 parallel holds | `max_per_client` respected |
| TC-54 | C | 50 simultaneous confirms of one hold | One reservation |
| TC-55 | C | Confirm and release race, repeated | Exactly one wins; counters correct |
| TC-56 | C | Confirm at the expiry boundary against a competing hold on a full slot | Never both succeed |
| TC-57 | C | Random mix of all operations with two sweepers | Invariants hold; no deadlocks |
| TC-58 | C/E | Kill an instance during load | Invariants hold |

## Security, errors, operations

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-60 | A | No key or wrong key | 401 |
| TC-61 | A | Client key on an admin route; admin key on a hold route | 403 |
| TC-62 | A | Client B reads, confirms, releases, cancels client A's resources | 404 |
| TC-63 | A | Body over 16 KiB; wrong content type | 413; 415 |
| TC-64 | A | Every error response | Valid problem+json matching the contract |
| TC-65 | I | Slot lock held longer than the lock timeout | 503 with `Retry-After` |
| TC-66 | E | Database down | `/healthz` 200, `/readyz` 503 |
| TC-67 | E | Metrics and logs after traffic | Required series present; no API key in logs |
| TC-68 | E | SIGTERM with requests in flight | They complete (server unit test); the container exits 0 within 15 s (end to end) |

## Load and delivery

| ID | Level | Scenario | Expected |
|---|---|---|---|
| TC-70 | L | 200 holds/s on one slot | p99 < 150 ms |
| TC-71 | L | 500 slot reads/s | p99 < 50 ms |
| TC-72 | R | `make image` for amd64 and arm64 | Builds; runs as non-root |
| TC-73 | R | Fresh clone, `docker compose up` | API ready after the migrate step |

## Traceability

| Requirement | Test cases |
|---|---|
| BR-01 | TC-12, TC-50, TC-51, TC-57 |
| BR-02 | TC-17, TC-18, TC-32 |
| BR-03 | TC-06, TC-17 |
| BR-04 | TC-31, TC-54 |
| BR-05 | TC-13, TC-53 |
| BR-06 | TC-14, TC-34 |
| BR-07 | TC-15, TC-16, TC-39 |
| BR-08 | TC-04, TC-05 |
| BR-09 | TC-62 |
| FR-01 | TC-01, TC-02 |
| FR-02 | TC-01, TC-06 |
| FR-03 | TC-03 |
| FR-04 | TC-04, TC-05, TC-14 |
| FR-05 | TC-10, TC-11, TC-19 |
| FR-06 | TC-12 |
| FR-07 | TC-20, TC-21, TC-23, TC-24, TC-25, TC-52 |
| FR-08 | TC-22 |
| FR-09 | TC-40 |
| FR-10 | TC-30, TC-31, TC-42 |
| FR-11 | TC-32, TC-33 |
| FR-12 | TC-35, TC-36, TC-37, TC-55 |
| FR-13 | TC-41 |
| FR-14 | TC-38, TC-39 |
| FR-15 | TC-60, TC-61 |
| FR-16 | TC-64 |
| FR-17 | TC-66, TC-67 |
| NFR-01 | TC-50 to TC-57 |
| NFR-02 | TC-70 |
| NFR-03 | TC-71 |
| NFR-04 | TC-50 |
| NFR-05 | TC-58 |
| NFR-06 | TC-57 |
| NFR-07 | TC-65 |
| NFR-08 | TC-60, TC-63, TC-67 (hashing, constant time and SQL parameters by review) |
| NFR-09 | TC-67 |
| NFR-10 | Quality gates in the test strategy |
| NFR-11 | TC-68, TC-73 |
| NFR-12 | TC-72 |
