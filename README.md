# ContentHub

> A lightweight Zhihu / Xiaohongshu-style content platform backend, written in Go.

**Summary.** ContentHub is a read-heavy content service where users register, publish text+image posts, follow each other, like, and comment. It is built as a clean three-layer Go application (handler → service → repository) on top of **MySQL** (durable store) and **Redis** (hot-path cache, counters, and rate limiting). The design deliberately targets the classic content-feed workload — many reads, fewer writes — and demonstrates the caching, pagination, and consistency patterns a production content backend needs. The whole stack (MySQL + Redis + the API) starts with a single `docker compose up`, and the service layer ships with a 77% unit-test suite including a concurrent-like idempotency test. It is **Project 1** of a four-project backend suite; later projects turn this publish flow into a distributed moderation pipeline, add observability, and add a Java risk-control service + gateway.

> Author: **Zhao Songyan (WindyRivers)** · sole author of all four projects.

---

## Backend portfolio — how the four projects relate

This repo is **Project 1** of a four-project backend suite built around one connected business line — a content platform plus the moderation system that governs it. Each project is its own repository and runs independently; together they tell a single, product-minded story.

| # | Project | Stack | Repo |
|---|---------|-------|------|
| **1** | **ContentHub** — content platform (publish / feed / social) | Go, Gin, GORM, MySQL, Redis, JWT | **← this repo** |
| 2 | ModeratePipe — distributed moderation pipeline | Go, gRPC, Kafka, Redis, MySQL | [moderate-pipe](https://github.com/WindyRivers/moderate-pipe) |
| 3 | ObserveStack — observability & reliability | Prometheus, Grafana, pprof, k6 | [observe-stack](https://github.com/WindyRivers/observe-stack) |
| 4 | GuardGate — Java risk service + API gateway | Java 17, Spring Boot 3, Spring Cloud Alibaba, gRPC | [guard-gate](https://github.com/WindyRivers/guard-gate) |

```mermaid
flowchart LR
    P1["1 · ContentHub<br/>content platform"] -->|publish flow evolves into| P2["2 · ModeratePipe<br/>async moderation"]
    P2 -->|instrumented & monitored by| P3["3 · ObserveStack<br/>metrics · dashboards · load tests"]
    P2 -->|risk gRPC + Kafka, fronted by| P4["4 · GuardGate<br/>Java risk service + gateway"]
```

- **ContentHub → ModeratePipe:** Project 2 takes *this* project's synchronous "publish a post" flow and turns it into an asynchronous, independently-scaled moderation pipeline (Kafka + gRPC).
- **ModeratePipe → ObserveStack:** Project 3 is the observability layer over Project 2's services (Prometheus / Grafana / k6 / pprof).
- **ModeratePipe → GuardGate:** Project 4 adds a **Java** risk-control service (consumes Project 2's Kafka topics, answers its Review Service over gRPC) plus a unified API gateway in front of the system — making the whole thing polyglot (Go + Java).

Each project is independently deployable by design; the most integrated runnable demo is Project 2 + Project 4 together (GuardGate's `--profile full`).

---

## Table of Contents
- [Features](#features)
- [Architecture](#architecture)
- [Core Technical Highlights](#core-technical-highlights)
- [Quick Start](#quick-start)
- [API Documentation](#api-documentation)
- [Testing](#testing)
- [Load Test Results](#load-test-results)
- [Project Layout](#project-layout)
- [Future Improvements](#future-improvements)

---

## Features

- **Users & Auth** — registration (bcrypt-hashed passwords), login by username *or* email, JWT access + refresh tokens with rotation, profile updates.
- **Social graph** — follow / unfollow, "following" feed.
- **Content** — publish / edit / soft-delete posts (title, body, image URLs, tags), post detail, global latest feed, following feed.
- **Interactions** — idempotent likes with Redis counters, two-level comments (comment + reply).
- **Caching** — cache-aside post detail with negative caching (cache-penetration defence), Redis INCR/DECR counters flushed to MySQL by a background job, token-bucket rate limiting on login and post creation.
- **Ops** — structured logging (zap), request IDs, panic recovery, liveness/readiness probes, graceful shutdown, one-command Docker Compose stack, auto-generated Swagger docs.

## Architecture

Three-layer architecture with a strict dependency direction (`handler → service → repository`). Handlers never touch SQL; the service layer holds all business logic and depends only on repository *interfaces*, which is what makes it unit-testable with in-memory mocks.

```mermaid
flowchart TD
    Client[HTTP Client] -->|JSON REST| MW

    subgraph API[Go API Service · Gin]
        MW[Middleware<br/>RequestID · Logger · Recovery<br/>JWT Auth · Rate Limit] --> H[Handlers<br/>bind + validate + render]
        H --> S[Services<br/>business logic]
        S --> R[Repositories<br/>GORM]
        S --> C[Cache helpers<br/>PostCache · CounterCache]
    end

    R -->|SQL| MySQL[(MySQL 8.0<br/>durable source of truth)]
    C -->|GET/SET/INCR<br/>SETNX/SPOP| Redis[(Redis 7<br/>detail cache · counters<br/>rate-limit buckets)]
    S -. periodic flush .-> Job[CounterSyncJob<br/>Redis deltas → MySQL]
    Job --> R
```

**Request flow (read):** `GET /posts/:id` → Auth-optional middleware → handler → `PostService.GetDetail` → check Redis (`PostCache`) → on miss, load from MySQL, repopulate cache, seed counters → overlay live like/comment counts from Redis → render.

**Request flow (write):** `POST /posts/:id/like` → Auth middleware → handler → `InteractionService.Like` → insert into `likes` (unique index guards idempotency) → `INCR` Redis counter + mark post dirty → return. The `CounterSyncJob` later flushes the Redis delta into `posts.like_count`.

## Core Technical Highlights

Each of these is a self-contained topic you can talk through in an interview.

### 1. Cursor (keyset) pagination vs. OFFSET pagination
The feeds use **keyset pagination**: `WHERE id < :cursor ORDER BY id DESC LIMIT :n`, returning an opaque base64 cursor (the last id of the page).
- **Why not OFFSET?** `LIMIT n OFFSET m` forces MySQL to scan and *discard* `m` rows before returning `n`, so cost grows linearly with page depth — the infamous `LIMIT 100000, 20` slowdown. It's also unstable: rows inserted/deleted between requests cause duplicates or skips.
- **Keyset** is an index range scan of constant cost regardless of depth, and is stable under concurrent inserts. Because the primary key is monotonically increasing, `id DESC` equals reverse-chronological order.
- Implementation: `internal/repository/post_repo.go` (`ListGlobal`), cursor codec in `internal/service/cursor.go`. The service fetches `limit+1` rows to know whether a next page exists without a second `COUNT` query.

### 2. Cache-Aside + cache-penetration defence
Post detail pages use the **Cache-Aside** pattern (`internal/cache/postcache.go`): read Redis → on hit deserialize → on miss read MySQL, populate cache, return.
- **Cache penetration** (requests for ids that don't exist, e.g. a scraper hitting random ids) would let every miss fall through to MySQL. Defence: cache a short-lived **negative tombstone** for missing ids so repeated bad requests are served from Redis.
- **Bloom filter alternative:** a Bloom filter in front of the cache answers "definitely absent / possibly present" with near-zero memory per key and no per-id tombstone — better when the invalid key space is effectively unbounded. Trade-offs: false positives, and the filter must be extended/rebuilt as posts are created. This project uses the simpler negative-cache; the Bloom filter is the natural next step.
- **Cache avalanche** is mitigated with per-key TTL jitter (±20%) so entries don't all expire simultaneously.
- On edit/delete the cache is **invalidated** (deleted), not rewritten in place, to avoid a stale-write racing a concurrent read.

### 3. Redis counters ↔ MySQL eventual consistency
Like/comment counts are **not** written to MySQL on every interaction.
- **Why:** a viral post would turn every like into an `UPDATE posts SET like_count = like_count + 1 WHERE id = ?` on the *same hot row*, serialising behind a row lock — a write bottleneck.
- **Design:** `INCR` a Redis counter (a single in-memory atomic op) and mark the post "dirty"; the `CounterSyncJob` (`internal/service/sync_job.go`) periodically flushes dirty posts' counters back into MySQL. Redis is the source of truth while a post is hot; MySQL trails by at most one flush interval (eventual consistency). Counters are re-seeded from MySQL on a cold read, so a Redis restart never loses more than the un-flushed delta.
- **Subtle correctness point (and a real bug I fixed):** counters are seeded from the post's *denormalized* `like_count` column (which excludes the in-flight delta), **not** from a live `COUNT(*)` of the likes table. Seeding from `COUNT(*)` — which already includes the row just inserted — races against the `INCR` and double-counts. The concurrent-like test caught this.

### 4. Idempotent likes under concurrency
"100 rapid repeated likes from the same user must not corrupt the count."
- The `(user_id, post_id)` **composite unique index** is the serialization point. `INSERT ... ON CONFLICT DO NOTHING` returns `RowsAffected`, so only the *one* insert that actually happened increments the counter; all duplicates are no-ops. Application logic never has to lock.
- Verified by `TestLike_Concurrent_SameUser` (100 goroutines → count stays 1) and `TestLike_Concurrent_DistinctUsers` (100 users → count is exactly 100), both run under `-race`.

### 5. Rate limiting with a Redis token bucket
Login (per IP) and post creation (per user) are protected by a **token-bucket** limiter (`pkg/ratelimit`), executed as a single **Lua script** so refill-and-consume is atomic on the Redis server — correct even when multiple app instances share one Redis.
- Token bucket vs. fixed window: the bucket smooths bursts while bounding the sustained rate, and avoids the fixed-window boundary spike where up to 2× the limit slips through across the window edge.
- The middleware **fails open** on a Redis error, preferring availability over strict limiting for this protection class.

### 6. Security
- Passwords: **bcrypt** (salted, adaptive cost) — identical passwords never collide, and cost scales with hardware.
- **JWT** enforces the HMAC algorithm on parse to block the `alg=none` / algorithm-confusion attack, and separates access vs. refresh token types so a refresh token can't be replayed as an access token.
- **SQL injection:** GORM uses parameterised queries (prepared statements) — user input is sent as bound parameters, never concatenated into SQL text, so it can't change the query's structure. `PrepareStmt` also caches these statements.
- **XSS:** post content is stored raw and returned **JSON-encoded** (not HTML-rendered) via `c.JSON`, which escapes `<`, `>`, `&`; the API is not an HTML sink. Rendering clients must still escape on output — the API contract is "content is untrusted text."
- Login returns the **same error** for unknown-account and wrong-password, preventing user enumeration.

## Quick Start

### Option A — Docker Compose (recommended, zero setup)

```bash
docker compose up --build
```

This starts MySQL 8, Redis 7, and the API. The app waits for both stores to be healthy, runs schema migration (GORM `AutoMigrate`) on boot, then serves on **http://localhost:8080**. No manual database setup required.

Smoke test:
```bash
# Register
curl -s -X POST http://localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"alice","email":"alice@example.com","password":"password1"}'

# Login → grab the access_token
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"account":"alice","password":"password1"}'

# Publish a post (replace $TOKEN)
curl -s -X POST http://localhost:8080/api/v1/posts \
  -H 'Content-Type: application/json' -H "Authorization: Bearer $TOKEN" \
  -d '{"title":"Hello","content":"my first post","tags":["intro"]}'

# Global feed
curl -s "http://localhost:8080/api/v1/posts?limit=20"
```

### Option B — Run locally

Requires Go 1.23+ and reachable MySQL + Redis.

```bash
cp .env.example .env          # edit connection details as needed
make run                      # go run ./cmd/server
# or
make build && ./bin/server
```

Configuration is via environment variables (see `.env.example`); a local `.env` is loaded automatically, and real env vars always override it (12-factor precedence).

## API Documentation

Interactive Swagger UI is served at **http://localhost:8080/swagger/index.html** once the app is running. The spec is generated from handler annotations with [swaggo/swag](https://github.com/swaggo/swag):

```bash
make swagger    # regenerate docs/ after changing handler annotations
```

Key endpoints (all under `/api/v1`):

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/auth/register` | – | Create an account |
| POST | `/auth/login` | – | Log in (rate limited per IP) |
| POST | `/auth/refresh` | – | Rotate tokens |
| GET | `/users/me` | ✔ | Current user |
| POST/DELETE | `/users/:id/follow` | ✔ | Follow / unfollow |
| GET | `/posts` | optional | Global feed (cursor paginated) |
| POST | `/posts` | ✔ | Publish (rate limited per user) |
| GET | `/posts/following` | ✔ | Following feed |
| GET | `/posts/:id` | optional | Post detail (cache-aside) |
| PATCH/DELETE | `/posts/:id` | ✔ (owner) | Edit / delete |
| POST/DELETE | `/posts/:id/like` | ✔ | Like / unlike (idempotent) |
| GET/POST | `/posts/:id/comments` | mixed | List / create comments |
| GET | `/healthz`, `/readyz` | – | Liveness / readiness |

Every response uses a unified envelope: `{ "code": <int>, "message": <string>, "data": <object> }`.

## Testing

```bash
make test          # all tests
make test-cover    # service-layer coverage summary
```

- **Service-layer coverage: 77.5%** (requirement was ≥ 60%).
- Unit tests mock the repository interfaces with concurrency-safe in-memory fakes; the cache tests run against **miniredis** (an in-process Redis) so `INCR`, `SETNX`, TTLs and the counter pipeline behave exactly as in production.
- Highlighted tests: `TestLike_Concurrent_SameUser` / `_DistinctUsers` (idempotency under 100 goroutines, run with `-race`), `TestLikeThenDetail_CacheConsistency` (like → cached detail shows the live count), `TestGetDetail_NegativeCache` (penetration guard), `TestCounterSyncJob_FlushesToDB` (Redis → MySQL flush), plus JWT and rate-limiter tests.

## Load Test Results

Two ways to measure the read-heavy feed hot path:

**1. Full stack over HTTP** — `scripts/loadtest.sh` drives `GET /posts` with [`hey`](https://github.com/rakyll/hey) against the running Docker stack:
```bash
SEED=1 ./scripts/loadtest.sh          # seed 200 posts, then load test
```

**2. In-process harness** — `TestLoadFeed` (gated by `LOADTEST=1`) hammers `PostService.GlobalFeed` directly, exercising cursor decoding, the keyset query, author batch-loading, and the per-post live-count overlay against miniredis.

Baseline measured with the in-process harness (64 workers, 5s, 1,000 posts, 20/page) on the development machine:

| Metric | Value |
|---|---|
| Throughput | **≈ 2,830 req/s** |
| p50 latency | **21.7 ms** |
| p90 latency | 31.2 ms |
| p95 latency | 34.2 ms |
| p99 latency | **42.5 ms** |

> **Honest scope note:** these numbers are from the *in-process* harness with in-memory repositories (no real MySQL round-trip) and **miniredis**, which serialises commands and is slower than a real Redis. The current count overlay issues ~2 Redis reads per post (≈40 per 20-item page), so this figure is dominated by that Redis chatter — see improvement #2 below. Treat it as a **relative baseline** for Project 4's optimisation work, not an absolute production SLO. Reproduce with:
> ```bash
> LOADTEST=1 go test ./internal/service/ -run TestLoadFeed -v -count=1
> ```

## Project Layout

```
content-hub/
├── cmd/server/            # main: config, DI wiring, graceful shutdown
├── internal/
│   ├── config/            # viper env-var config
│   ├── model/             # GORM models (users, posts, likes, comments, follows)
│   ├── dto/               # request/response payloads (decoupled from models)
│   ├── repository/        # GORM data access (interfaces + impls) + DB/migrate
│   ├── cache/             # Redis client, PostCache (cache-aside), CounterCache
│   ├── service/           # business logic + tests (user, post, interaction, sync job)
│   ├── handler/           # thin Gin handlers with Swagger annotations
│   ├── middleware/        # auth, rate limit, logging, recovery, request id
│   └── router/            # route wiring
├── pkg/                   # reusable, app-agnostic packages
│   ├── jwt/  hash/  logger/  ratelimit/  response/
├── docs/                  # generated Swagger spec
├── scripts/loadtest.sh    # hey-based feed load test
├── docker-compose.yml     # MySQL + Redis + app
├── Dockerfile             # multi-stage static build
└── Makefile
```

## Future Improvements

1. **Event-driven count sync (Project 2 hook).** Replace the polling `CounterSyncJob` with a Kafka consumer: publish like/comment events and flush counts on consume, lowering the MySQL lag from "one poll interval" to near-real-time and decoupling the write path entirely.
2. **Pipeline the feed count overlay.** The feed currently reads counts per post (an N+1 pattern on Redis, ~40 round-trips per page). Batch them into a single `MGET` / pipeline to cut feed latency substantially — the load-test caveat above quantifies the headroom.
3. **Bloom filter for penetration.** Add a Bloom filter of existing post ids in front of the negative cache for O(1) memory when the invalid id space is large.
4. **Feed fan-out / materialization.** For hot following-feeds, precompute per-user timelines (fan-out on write) or add a cache layer, instead of the current fan-in `WHERE user_id IN (...)` query.
5. **Observability (Project 4 hook).** Export Prometheus metrics (request latency histograms, cache hit ratio, counter-sync lag) and add pprof endpoints and distributed tracing so the numbers above can be tracked in Grafana and regressions caught automatically.
6. **Refresh-token revocation.** Maintain a server-side allowlist/denylist (in Redis) so refresh tokens can be revoked on logout or compromise, rather than relying solely on expiry.

---

*Part of a five-project backend suite: **(1) ContentHub** → (2) distributed moderation pipeline → (3) LLM moderation agent → (4) observability & reliability → (5) Java risk service + gateway.*
