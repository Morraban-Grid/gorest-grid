# Load test results

Run with `make load` on 2026-12-22.

## Environment

- Intel Core i7-13620H; Docker (WSL2) limited to 4 CPUs and 8 GB.
- One API instance and PostgreSQL 18 with default settings, plus k6 2.4.0, all on the same machine.
- 60 s per scenario at a constant arrival rate, each on an empty database.

## Results

| Scenario | Requirement | Rate | Requests | p50 | p95 | p99 | Max | Target p99 | Failures |
|---|---|---|---|---|---|---|---|---|---|
| Hold creation on one slot | NFR-02 | 200/s | 12,001 | 2.6 ms | 5.2 ms | 11.1 ms | 54 ms | < 150 ms | 0 |
| Slot read | NFR-03 | 500/s | 30,001 | 0.45 ms | 1.2 ms | 1.5 ms | 34 ms | < 50 ms | 0 |

No iteration was dropped.

## What this does not tell

- The maximum throughput was not searched for; these runs only check the targets.
- A real deployment adds network latency and a database on other hardware.
- The read scenario reads a slot without holds. Sold-out rejections were not load tested.
