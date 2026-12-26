<div align="center">

# Spiel

**A self-hosted, real-time multiplayer & singleplayer game suite shipped as a single Go binary.**

Privately gated for small groups of friends - zero external APIs, zero LLM calls, zero Node/bundler runtime, and strict plugin isolation across backend and frontend.

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7-DC382D?logo=redis&logoColor=white)](https://redis.io/)
[![Zero Node](https://img.shields.io/badge/UI-Vanilla%20ES%20Modules-F7DF1E?logo=javascript&logoColor=black)](#embedded-ui--themes)
[![Workflow](https://img.shields.io/badge/Workflow-Keel%20AI--Assisted-6E56CF)](https://github.com/rlpratyoosh/keel)
[![Repository](https://img.shields.io/badge/GitHub-rlpratyoosh%2Fspiel-181717?logo=github)](https://github.com/rlpratyoosh/spiel)

[About](#about) · [Games](#included-games) · [Install](#installation) · [Usage](#usage) · [Configuration](#configuration) · [Architecture](#architecture) · [AI Workflow](#automated-ai-assisted-workflow)

</div>

---

## About

**Spiel** (`github.com/rlpratyoosh/spiel`) is a standalone web game platform designed for trusted friend groups who want snappy, atmospheric browser games without public lobbies, ads, accounts everywhere, or third-party cloud dependencies.

It compiles down to a **single static Go binary** (`CGO_ENABLED=0`) that embeds:
- the complete vanilla ES module web UI and bespoke CSS themes via `go:embed`,
- all dictionaries, trivia packs, and comparison decks via `go:embed`, and
- idempotent PostgreSQL migrations via `go:embed`.

### Key Highlights

- **Privately gated accounts** - CLI-only provisioning (`spiel user add / passwd / delete / list`). No public signup, no guest sessions, no OAuth.
- **Persistent multi-game rooms** - Share a 4-character room code (`K7QM`) and play back-to-back matches across different games with a cumulative cross-game session scoreboard.
- **Four launch games (multiplayer + solo)** - Wordle, Krillion, Word Bomb, and Higher / Lower, with deterministic Daily modes for Wordle and Krillion.
- **Modular plugin architecture** - Backend plugins (`internal/games/<slug>/`) and frontend plugins (`web/games/<slug>/`) attach via strict interfaces. Adding a new game requires zero changes to auth, rooms, WebSockets, timers, or stats persistence.
- **Real-time & resilient** - Single-writer room actor goroutines, Redis checkpointing and Pub/Sub, subscribe-before-snapshot WebSocket sync, reconnect grace windows, deterministic host migration, and restart recovery.
- **Security by construction** - Argon2id password hashing with concurrency semaphore and dummy-hash timing defense, strict CSRF (`X-Requested-With: spiel`), exact WebSocket `Origin` validation, tight CSP (`style-src 'self'`, no inline scripts/styles, no unsafe DOM sinks), and zero-answer-leak guarantees for Krillion.
- **Mobile-first & desktop-ready** - `100dvh` layouts, `>= 44px` tap targets, Web Audio API synthesized sound cues with mute toggle, `prefers-reduced-motion` support, and keyboard shortcuts on desktop.

---

## Included Games

Every game runs through the same `game.Plugin` interface in both multiplayer rooms and singleplayer sessions, with its own dynamically loaded theme (`data-game="<slug>"`).

| Game | Slug | Players | Modes | Visual Theme | Bundled Dataset |
| --- | --- | --- | --- | --- | --- |
| **Wordle** | `wordle` | 2-12 MP, Solo | Daily, Solo Unlimited, MP Race | Dark slate board, tile flip animations, built-in touch keyboard, color-only opponent mini-grids | `2,334` answers + `2,333` extra guesses (`4,667` valid guesses) |
| **Krillion** | `krillion` | 2-12 MP, Solo | Daily, Solo Unlimited, MP Dive | Deep-sea bathymetric theme, phase progress bar, depth standings, rarity tier & collision badges | `10` curated prompts, `77` pre-tiered answers (`core.json`) |
| **Word Bomb** | `wordbomb` | 2-8 MP, Solo | Solo Survival, MP Elimination | Industrial ember arena, pulsing fragment core, live fuse bar, live keystroke strip, bonus alphabet checklist | `63,849` deduplicated English words |
| **Higher / Lower** | `higherlower` | 2-12 MP, Solo | Solo Endless, MP Showdown, MP Elimination | Editorial split-stage duel cards, masked Item B value until reveal, `ArrowUp`/`ArrowDown` & `H`/`L` shortcuts | `5` decks, `24` items each (`120` items total) |

### Game Rules at a Glance

- **Wordle** - 5-letter English word, 6 guesses max. Canonical two-pass evaluation (greens locked before yellows). Invalid words never consume a guess. In multiplayer, opponents see **tile colors only** (never letters), and `target_word` stays hidden until reveal rules permit. Solved score: `(7 - guesses_used) * 100`.
- **Krillion** - 7-prompt trivia dive where rarer valid answers descend deeper (`1 pt = 10 m`, max `700 pts` / `7,000 m`). Six tiers: *Plankton* (`10`), *Too Clever* (`15`), *Schooler* (`30`), *Rare* (`60`), *Deep Cut* (`85`), and *One in a Krillion* (`100`). Includes Unicode NFKC/NFD normalization, length-gated fuzzy matching (exact-only for *Deep Cut* and *One in a Krillion*), anti-probing (`120`-byte cap, `750ms` cooldown, `8` attempts max), and a 50% floor collision penalty when players match the same entity. **Zero-disclosure invariant:** answer pools, canonical IDs, canonical names, aliases, and other players' raw inputs never leave the server.
- **Word Bomb** - Type any unused dictionary word containing the active 2- or 3-letter fragment before the fuse expires (`fuse_ms = max(3500, initial_fuse_ms - turn_index * 250)`). Live keystrokes broadcast ephemerally (`SkipCheckpoint: true`, max 64 ASCII chars). Clearing the 21- or 26-letter checklist grants `+1` life (max 3) and resets the checklist. Solo Survival tracks `extra.best_word_streak`.
- **Higher / Lower** - Predict whether Item B is higher or lower than Item A (exact ties count as correct). Pairs are always drawn from the same deck and metric (`countries`, `world_cities`, `peaks`, `cinema`, `science_space`). Item B's value is omitted until reveal. Timed picks score `100 + floor(50 * max(0, round_ms - elapsed_ms) / round_ms)`. Showdown plays 10 rounds; Elimination runs until one survivor remains (with sudden death if all active players miss simultaneously).

---

## Installation

### Prerequisites

- **Go 1.26+** (see [go.mod](go.mod))
- **PostgreSQL 17** and **Redis 7** (included in [compose.yml](compose.yml))
- **Docker** with Compose (for running PostgreSQL and Redis locally)
- **OpenSSL** (or any CSPRNG tool) to generate `SPIEL_DAILY_SALT`

### 1. Clone the repository

```bash
git clone https://github.com/rlpratyoosh/spiel.git
cd spiel
```

### 2. Start PostgreSQL and Redis

```bash
docker compose up -d postgres redis
```

The bundled [compose.yml](compose.yml) starts:
- `postgres:17-alpine` on `127.0.0.1:5432` (database `spiel`, user `spiel`, default password `spiel_dev_password`),
- `redis:7-alpine` on `127.0.0.1:6379` configured with `--maxmemory 128mb --maxmemory-policy noeviction` so live game state is never silently evicted.

### 3. Build the standalone binary

```bash
CGO_ENABLED=0 go build -o spiel ./cmd/spiel
```

No Node.js, npm, or frontend build step is needed. All web assets, SQL migrations, and default game datasets are embedded directly inside `./spiel`.

### 4. Configure environment variables

Copy [.env.example](.env.example) to `.env`, set a real `SPIEL_DAILY_SALT`, and export the variables into your shell:

```bash
cp .env.example .env
# Edit .env and replace SPIEL_DAILY_SALT with the output of: openssl rand -hex 32
set -a && source .env && set +a
```

For quick local testing over plain HTTP on a non-localhost origin, also set `SPIEL_SECURE_COOKIES=false`.

> **Important:** Spiel reads environment variables directly and does **not** auto-load `.env` files.

### 5. Create your first account and start the server

```bash
./spiel user add --username admin --display-name "Admin" --admin
./spiel serve
```

Database migrations run automatically on startup (protected by a PostgreSQL advisory transaction lock). Verify the server is healthy:

```bash
curl -s http://localhost:8080/healthz
# {"db":"ok","redis":"ok","status":"ok"}
```

---

## Usage

### CLI Reference

All account management is intentionally CLI-only.

```text
usage: spiel <command> [args]
commands:
  serve   start the spiel HTTP and WebSocket server
  user    manage user accounts (add, passwd, delete, list)
```

| Command | Description | Required Env |
| --- | --- | --- |
| `./spiel serve` | Validates config, runs DB migrations, loads datasets, recovers active rooms/solos from Redis, and starts HTTP/WS server with graceful `SIGINT`/`SIGTERM` shutdown | `SPIEL_DATABASE_URL`, `SPIEL_REDIS_URL`, `SPIEL_DAILY_SALT` |
| `./spiel user add --username <name> [--display-name "<label>"] [--admin]` | Creates a user with an interactive no-echo TTY password prompt (`8..128` UTF-8 bytes) | `SPIEL_DATABASE_URL` |
| `./spiel user passwd --username <name>` | Updates password via no-echo TTY prompt, revokes all active DB sessions, and publishes immediate revocation if Redis is configured | `SPIEL_DATABASE_URL` (optional: `SPIEL_REDIS_URL`) |
| `./spiel user delete --username <name>` | Deletes user (cascading history in PostgreSQL) and publishes immediate cleanup if Redis is configured | `SPIEL_DATABASE_URL` (optional: `SPIEL_REDIS_URL`) |
| `./spiel user list` | Lists usernames, display names, roles, and creation timestamps | `SPIEL_DATABASE_URL` |

Notes on user accounts:
- `username` must match `^[a-z0-9._-]{2,32}$`.
- `display_name` defaults to `username` and must be `1..64` UTF-8 characters.
- `avatar_color` is assigned deterministically from an 8-color accessible palette derived from `username`.
- `user add` and `user passwd` require an interactive TTY stdin and fail fast with a non-zero exit code if input is piped.

### Playing in the Browser

1. Open `SPIEL_BASE_URL` (default `http://localhost:8080`) and sign in with a provisioned account.
2. From the **Hub** (`/`):
   - **Multiplayer Room** - Click **Create Room** to allocate an unambiguous 4-character code (alphabet excludes `0/O/1/I/L`, up to 16 users including spectators), or enter a friend's room code to join (`/room/{CODE}`).
   - **Solo / Daily** - Launch any game directly from its card (`/solo/{sessionId}`). Daily runs lock to the current UTC date and allow seamless resume if you disconnect before finishing.
   - **Stats & Leaderboards** - Review personal streaks and match history (`/stats`) or group leaderboards (`/leaderboard/{slug}`).
3. Inside a **Lobby**:
   - The host picks any registered game, tunes its schema-driven match settings, and starts the match once active players fall within `MinPlayers..MaxPlayers`.
   - After a match finishes, the room lands on the match summary and cumulative session scoreboard (`base_points = max(0, N - rank + 1)` plus `+1` win bonus). The host can immediately replay, switch games, or return to the lobby without recreating the room.
   - Late joiners and forfeited players spectate spoiler-free until the next match.

### HTTP & WebSocket API

All mutating `/api/*` requests (`POST`, `PUT`, `PATCH`, `DELETE`) require the CSRF header `X-Requested-With: spiel`. Unknown `/api/*` paths return JSON `404` (never `index.html`).

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| `GET` | `/healthz` | Public | Returns `200` when PostgreSQL and Redis pings succeed (`503` otherwise) |
| `POST` | `/api/auth/login` | Public | Authenticates `{ username, password }`, sets `spiel_session` cookie, rate-limited per IP |
| `POST` | `/api/auth/logout` | Session | Revokes session, closes tied WebSockets (`4001`), clears cookie, returns `200` |
| `GET` | `/api/auth/me` | Session | Returns current `{ user }` |
| `GET` | `/api/games` | Session | Lists registered plugins (`meta` + `config_schema`) |
| `GET` | `/api/stats/me` | Session | Per-game stats, streaks, daily status, and recent matches (`?limit=20`, max `50`) |
| `GET` | `/api/leaderboard/{slug}` | Session | Group leaderboard sorted by `best_score DESC, wins DESC, best_streak DESC` |
| `POST` | `/api/rooms` | Session | Creates a multiplayer room (cap: `5` hosted rooms/user) -> `201 { code }` |
| `GET` | `/api/rooms/{code}` | Session | Returns room lobby preview (normalizes code to uppercase) |
| `POST` | `/api/solo/{slug}` | Session | Starts or resumes `{ mode: "solo" | "daily", config }` (`201` created, `200` resumed, `409` daily conflict) |
| `GET` | `/ws?room={code}` | Session + Origin | Connects to a multiplayer room (max `3` tabs per user per scope) |
| `GET` | `/ws?solo={session_id}` | Session + Origin | Connects to an owned solo/daily session (`403` on non-owner) |
| `GET` | `/games/{slug}/game.js` | Public | Serves embedded frontend plugin module (slug validated against `game.Registry`) |
| `GET` | `/games/{slug}/theme.css` | Public | Serves embedded plugin stylesheet (slug validated against `game.Registry`) |

WebSocket messages use typed JSON envelopes:
- **Client -> Server:** `lobby.select_game`, `lobby.set_ready`, `lobby.start`, `lobby.return_to_lobby`, `lobby.kick`, `lobby.leave`, `game.action`, `ping`
- **Server -> Client:** `room.snapshot`, `game.state`, `game.event`, `match.finished`, `pong`, `error`

All errors follow a consistent structure across 25 centralized codes in [internal/apperr/errors.go](internal/apperr/errors.go):
- REST: `{ "error": { "code": "<snake_case>", "message": "<human readable>" } }`
- WebSocket: `{ "type": "error", "payload": { "code": "<snake_case>", "message": "<human readable>" } }`

### Extending with a New Game Plugin

1. Implement `game.Plugin` in `internal/games/<slug>/` (never import core packages like `internal/room`, `internal/ws`, `internal/api`, `internal/stats`, or sibling games).
2. Add the frontend module and stylesheet in `web/games/<slug>/game.js` and `web/games/<slug>/theme.css` exporting `{ slug, themeClass, mount(containerEl, ctx) }`.
3. Register the plugin with one line in [internal/games/register.go](internal/games/register.go).

---

## Configuration

A ready-to-copy template is provided in [.env.example](.env.example) (required variables uncommented, defaults commented out). Remember that Spiel reads environment variables directly without auto-loading `.env`.

### Environment Variables

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `SPIEL_DATABASE_URL` | **Yes** | - | PostgreSQL connection URI (`postgres://user:pass@host:5432/db?sslmode=...`) |
| `SPIEL_REDIS_URL` | **Yes** (`serve`) | - | Redis connection URI (`redis://127.0.0.1:6379/0`). Optional for `spiel user passwd`/`delete` to publish live revocations |
| `SPIEL_DAILY_SALT` | **Yes** (`serve`) | - | Persistent secret salt (`>= 32` UTF-8 bytes) for deterministic daily HMAC-SHA256 seeds |
| `SPIEL_ADDR` | No | `:8080` | HTTP/WebSocket listen address |
| `SPIEL_BASE_URL` | No | `http://localhost:8080` | Canonical origin (`http://` or `https://`) for exact WebSocket `Origin` checks, CSP `connect-src`, and links. Must not contain a path (no trailing slash), query string, fragment, or userinfo |
| `SPIEL_DATA_DIR` | No | *(embedded)* | Override directory for static game datasets. When set, Spiel reads exclusively from it and fails fast on missing/invalid files (no fallback to embedded data) |
| `SPIEL_DB_MAX_CONNS` | No | `10` | PostgreSQL pool maximum connections (`2..25`) |
| `SPIEL_SESSION_TTL` | No | `720h` | Authenticated session lifetime (Go duration, `> 0`) |
| `SPIEL_ROOM_IDLE_TTL` | No | `2h` | Sliding idle TTL for rooms and solo/daily sessions (Go duration, `> 0`) |
| `SPIEL_RECONNECT_GRACE` | No | `60s` | Mid-match disconnect seat reservation window for multiplayer rooms (Go duration, `> 0`). Solo and daily runs are exempt |
| `SPIEL_SECURE_COOKIES` | No | `true` | Sets `Secure` attribute on `spiel_session` cookies. Logs a warning if `false` with an `https://` `SPIEL_BASE_URL` |
| `SPIEL_TRUST_PROXY` | No | `false` | Reads client IP from `SPIEL_REAL_IP_HEADER` for login rate limiting when `true` |
| `SPIEL_REAL_IP_HEADER` | No | `X-Real-IP` | Single-IP header trusted when `SPIEL_TRUST_PROXY=true`. Multi-value/comma-separated or malformed headers fall back to `RemoteAddr` |
| `POSTGRES_PASSWORD` | No | `spiel_dev_password` | Used by [compose.yml](compose.yml) only (not read by the Go binary) |

### Startup Validation (Fail Fast)

`spiel serve` validates every variable before opening network listeners (`internal/config/config.go`):
- Missing `SPIEL_DATABASE_URL` or `SPIEL_REDIS_URL` fails immediately.
- `SPIEL_DAILY_SALT` shorter than 32 UTF-8 bytes fails immediately.
- `SPIEL_DB_MAX_CONNS` outside `2..25` fails immediately.
- Non-positive `SPIEL_SESSION_TTL`, `SPIEL_ROOM_IDLE_TTL`, or `SPIEL_RECONNECT_GRACE` fails immediately.
- `SPIEL_BASE_URL` must be a bare `http://` or `https://` origin without path, query, fragment, or userinfo.

### Custom Dataset Overrides (`SPIEL_DATA_DIR`)

When `SPIEL_DATA_DIR` is set, Spiel expects this directory layout and validates all minimums at startup:
- `wordle/answers.txt` (`>= 365` lowercase 5-letter ASCII words) and `wordle/guesses.txt` (combined union `>= len(answers)`)
- `krillion/*.json` (`>= 7` prompts total, unique `pack_id`/`id`/`canonical_id`, valid tiers, zero cross-entity normalized collisions per prompt)
- `wordbomb/words.txt` (`>= 10,000` deduplicated lowercase ASCII alphabetic words, length `>= 2`)
- `higherlower/*.json` (`>= 1` deck, unique `deck_id`, `>= 20` items per deck, unique item `id`, finite numeric `value`)

### Per-Game Lobby Configuration Keys

These keys are declared dynamically by each plugin's `ConfigSchema()` and validated in `ValidateConfig()`:

| Game | Key | Type | Default | Allowed Values / Range |
| --- | --- | --- | --- | --- |
| `wordle` | `round_seconds` | `int` | `180` | `0` (untimed) or `60..600` |
| `krillion` | `preview_seconds` | `int` | `3` | `0..5` (ignored in `daily` mode) |
| `krillion` | `round_seconds` | `int` | `25` | `15..60` (ignored in `daily` mode) |
| `wordbomb` | `starting_lives` | `int` | `3` | `1..3` |
| `wordbomb` | `initial_fuse_ms` | `int` | `10000` | `6000..15000` |
| `wordbomb` | `difficulty` | `select` | `normal` | `easy` (50+), `normal` (20+), `hard` (8+) |
| `wordbomb` | `alphabet_mode` | `select` | `21` | `21` (excl. Q,V,X,Y,Z), `26` (full A-Z) |
| `higherlower` | `variant` | `select` | `showdown` | `showdown` (10 rounds), `elimination` |
| `higherlower` | `deck` | `select` | `mixed` | `mixed` or specific deck ID |
| `higherlower` | `round_ms` | `int` | `10000` | `5000..20000` |

### Production Deployment & Limits

- **Reverse proxy:** Forward WebSocket upgrades on `/ws` (`Upgrade`, `Connection: upgrade`, HTTP/1.1), configure long read/send timeouts (e.g., `3600s`) alongside Spiel's `25s` keepalive pings, terminate TLS, pass a single-IP `X-Real-IP`, and set `SPIEL_TRUST_PROXY=true` with `SPIEL_SECURE_COOKIES=true`.
- **Redis:** Bind to a private network with authentication enabled and keep `--maxmemory-policy noeviction` sized for expected active rooms.
- **Built-in runtime limits:** Login IP limiter (`10 req/min`, burst `10`, max `10,000` tracked IPs, `15m` idle LRU eviction in `internal/cli/serve.go`), Argon2id semaphore (`2` concurrent slots, `250ms` wait -> `503 auth_busy`), WS frame cap (`16 KiB` -> close `1009`), WS message rate (`20 msgs/sec`), `5` hosted rooms/user, `5` active non-daily solo sessions/user, `3` WS tabs/user/scope, `16` max occupancy/room, and `256` bounded `actionCh` capacity per actor.
- **Graceful shutdown:** On `SIGINT`/`SIGTERM`, Spiel stops accepting new connections, snapshots all active actors to Redis, closes open WebSockets with `1001 Going Away`, stops the auth revalidator, and drains DB/Redis pools.

---

## Architecture

```mermaid
flowchart LR
    Browser["Browser (Mobile & Desktop)\nEmbedded Vanilla ES Modules"]
    Proxy["Reverse Proxy\n(Optional: Nginx / Caddy / Traefik)"]
    Server["Spiel Server\n(Single Go Binary, go:embed)"]
    Core["Core Platform\nAuth · Rooms · WS Hub · Stats"]
    Plugins["Game Plugins\nwordle · krillion · wordbomb · higherlower"]
    Redis["Redis 7\nActive State · TTLs · Pub/Sub"]
    PG["PostgreSQL 17\nUsers · Sessions · Matches · Stats"]

    Browser <-->|"HTTPS REST + WS /ws"| Proxy
    Proxy <--> Server
    Server --> Core
    Core <-->|"game.Plugin interface"| Plugins
    Core <--> Redis
    Core <--> PG
```

### Repository Structure

```text
spiel/
├── cmd/spiel/          # Binary entrypoint
├── internal/
│   ├── api/            # REST handlers, CSRF/auth/CSP middleware, static serving
│   ├── apperr/         # 25 centralized error codes and HTTP status mapping
│   ├── auth/           # Argon2id hashing, sessions, IP rate limiter, revocations
│   ├── cli/            # `serve` and `user` CLI subcommands
│   ├── config/         # Environment loading, strict validation, proxy IP parsing
│   ├── dataset/        # Read-only dataset loaders and startup validation
│   ├── db/             # pgxpool wrapper and embedded SQL migrations (001_init.sql)
│   ├── game/           # Core Plugin interface, Registry, config schema, seed helpers
│   ├── games/          # Concrete plugins: wordle, krillion, wordbomb, higherlower + register.go
│   ├── redisstore/     # Redis keys, room/solo checkpoint stores, Pub/Sub envelopes
│   ├── room/           # Single-writer Actor runtime, lobby/solo lifecycle, recovery
│   ├── stats/          # Game-agnostic match persistence, daily locks, leaderboards
│   └── ws/             # Origin check, Hub, client loops, subscribe-before-snapshot handler
├── data/               # Embedded static datasets (wordle, krillion, wordbomb, higherlower)
├── web/                # Embedded vanilla ES module shell, CSS tokens, and game themes
├── tests/              # Unit, integration, E2E, AST arch audits, and manual UI smoke checklist
├── compose.yml         # Local PostgreSQL 17 + Redis 7 (noeviction)
├── .env.example        # Environment configuration template
├── spec.md             # Technical specification
├── architecture.md     # Architectural design & contracts
├── plan.md             # Milestone implementation plan (m0-m10)
├── tests-plan.md       # Test plan aligned 1-to-1 with milestones
├── dev-log.md          # Automated milestone development log
└── tests-log.md        # Automated milestone test log
```

### Embedded UI & Themes

The frontend under `web/` uses semantic HTML5, CSS custom properties, and vanilla ES modules with zero bundler or external asset fetches. Dynamic rendering relies strictly on safe DOM helpers (`textContent`, `createElement`) in [web/js/dom.js](web/js/dom.js) with no `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, inline `<script>`, `<style>` tags, or inline `style="..."` attributes - enforced automatically by `tests/unit/web/security_test.go`.

### Verification & Testing

```bash
# Build static binary
CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel

# Static analysis
go vet -tags="integration e2e" ./...

# Unit + AST architecture + web security tests (no Docker services required)
go test -race ./...

# Full suite including integration & E2E (start compose services first)
docker compose up -d postgres redis
SPIEL_TEST_REQUIRE_SERVICES=1 go test -race -tags="integration e2e" ./...
```

For manual or Playwright viewport smoke checks (`375x667` mobile with soft keyboard open and `1440x900` desktop), see [tests/e2e/ui/README.md](tests/e2e/ui/README.md).

---

## Automated AI Assisted Workflow

This project was designed, built, and verified end-to-end using an **Automated AI Assisted workflow** powered by **[Keel](https://github.com/rlpratyoosh/keel)**.

Keel orchestrated the repository from specification through completion across eleven sequential milestones (`m0` through `m10`) with strict separation between implementation, testing, and governance rules:

- **Planning & Governance:** [spec.md](spec.md), [architecture.md](architecture.md), [plan.md](plan.md), [tests-plan.md](tests-plan.md), [milestones.json](milestones.json), and [RULES.md](RULES.md) define the source-of-truth contracts, invariants, and milestone boundaries.
- **Milestone Execution (`m0`-`m10`):**
  - `m0` - Go module bootstrap, Compose stack, core plugin contract, and AST isolation audits
  - `m1` - Error codes, strict env config, PostgreSQL migrations, and Redis stores
  - `m2` - Argon2id auth, rate limiting, revocations, and CLI user provisioning
  - `m3` - Embedded static datasets, loaders, and startup validation
  - `m4` - Wordle and Krillion backend game plugins
  - `m5` - Word Bomb and Higher / Lower backend plugins plus registry wiring
  - `m6` - Stats persistence, daily reservation transactions, room actors, and recovery
  - `m7` - WebSocket hub, HTTP API server, security middleware, and `spiel serve`
  - `m8` - Embedded vanilla ES module shell UI and hub/lobby components
  - `m9` - Four bespoke frontend game plugins and CSP-safe themes
  - `m10` - Full-stack E2E game verification and UI browser smoke guide
- **Automated Verification & Audit Logs:** Every milestone was gated by build (`CGO_ENABLED=0`), `go vet`, race-enabled unit/integration/E2E tests, AST plugin-isolation checks, and frontend XSS/CSP audits, with full history recorded in [dev-log.md](dev-log.md) and [tests-log.md](tests-log.md).

Learn more about the workflow tool at **[github.com/rlpratyoosh/keel](https://github.com/rlpratyoosh/keel)**.

---

## Links & Source

- **Repository:** [https://github.com/rlpratyoosh/spiel](https://github.com/rlpratyoosh/spiel)
- **Automated Workflow Tool (Keel):** [https://github.com/rlpratyoosh/keel](https://github.com/rlpratyoosh/keel)
- **Project Docs:** [spec.md](spec.md) · [architecture.md](architecture.md) · [plan.md](plan.md) · [tests-plan.md](tests-plan.md)
