# Spiel: V1 Technical Specification

**Spiel** is a standalone, self-hosted multiplayer and singleplayer game suite shipped as a **single Go binary** with an embedded web UI, backed by PostgreSQL and Redis. It is privately gated for small groups of trusted friends, designed around a strict plugin architecture so new games can be added independently without modifying platform core code.

---

## 1. Goals & Scope Boundaries

### V1 In Scope

* **Privately gated accounts:** Admin-provisioned accounts via CLI only (no public registration, no anonymous guests).
* **Modular game plugin architecture:** Both backend (`internal/games/<slug>/`) and frontend (`web/games/<slug>/`) adhere to strict plugin interfaces; adding a new game requires zero changes to auth, rooms, WebSocket transport, timers, or stats persistence.
* **Four launch games (Multiplayer + Singleplayer):**
1. **Wordle** (`wordle`)
2. **Krillion** (`krillion`)
3. **Word Bomb** (`wordbomb`)
4. **Higher / Lower** (`higherlower`)


* **Persistent multi-game rooms:** Friends join one room code, play back-to-back matches across different games without recreating the lobby, and track a cumulative session scoreboard.
* **Real-time synchronization via Redis + WebSockets:** Authoritative server-side timers, state transitions, reconnect grace periods, and spectator handoff for late joiners.
* **Persistent stats & streaks in PostgreSQL:** Per-user, per-game match history, win streaks, daily completion locks, and group leaderboards.
* **Bespoke, responsive UI:** Mobile-first ergonomics (`100dvh`, touch targets `>= 44px`) paired with rich desktop layouts and distinct, atmospheric visual themes per game, embedded via `go:embed` with zero Node/bundler dependency.
* **Zero external API/LLM dependencies:** All dictionaries and trivia/stat datasets are pre-built static files bundled with the project.

### V1 Explicit Non-Goals

* Public signups, guest sessions, OAuth, or public matchmaking / room browsers.
* Voice chat, video chat, or persistent room text chat history.
* Live LLM-based answer judging for Krillion.
* Custom in-app dataset/pack editors (datasets are static JSON/text assets loaded at startup).
* Horizontal multi-instance clustering with distributed room migration (Redis Pub/Sub and state contracts keep the boundary clean, while V1 targets a single authoritative game server process).

---

## 2. System Architecture & Runtime Invariants

```text
Browser (Mobile & Desktop)
   │  HTTPS (REST API + Persistent WebSocket /ws)
   ▼
Reverse Proxy (Optional: Nginx / Caddy / Traefik)
   │
   ▼
Spiel Server (Single Go Binary, go:embed UI + Static Datasets)
   ├── Core Platform
   │     ├── Auth & Session Middleware (PostgreSQL)
   │     ├── Room Manager & Single-Writer Room Actors
   │     ├── WebSocket Hub & Reconnect Manager
   │     └── Plugin Registry ──► [ wordle | krillion | wordbomb | higherlower ]
   ├── Redis 7 (Active room state, presence TTLs, Pub/Sub event bus)
   └── PostgreSQL 17 (Users, sessions, match history, stats, daily locks)

```

### Hard Invariants

1. **Server-Authoritative Game State:** Clients only send *intent* (`guess`, `submit_answer`, `pick_higher`, `start_match`). The server owns all PRNG seeds, timers, scoring, and secret state.
2. **Zero Secret Leakage & Disclosure Boundaries:** Game plugins **must** project state through `ViewForPlayer(state, playerID)` before anything touches the network.
   * **Permanent Non-Disclosure (Krillion):** Krillion answer pools, valid answers, top-tier answers, and other players' submitted answer strings must **never** be serialized to clients or persisted in PostgreSQL (`matches`, `match_players`), HTTP responses, WebSocket frames, share summaries, or logs -- during a round, after a round, or after match end.
   * **Pre-Reveal Secrecy (Wordle & Higher/Lower):** Hidden targets (Wordle solution word, Higher/Lower hidden Item B numeric value) must never be serialized to a viewer before their explicit reveal condition defined in Section 8.
3. **Single-Writer Room Concurrency & Backpressure:** Each active room runs a dedicated goroutine (actor) consuming actions and ticks sequentially from bounded channels (`actionCh`, capacity `256`, plus a dedicated high-priority `controlCh` for ticks, disconnects, `lobby.leave`, auth revocations, and shutdown; other `lobby.*` messages share `actionCh`). No two goroutines mutate the same match state concurrently. If `actionCh` is full, excess client intents are dropped non-blocking with a WebSocket `error` (`actor_overloaded`); ticks, disconnects, leaves, revocations, and lifecycle control signals are never dropped.
4. **Strict Plugin Isolation:** Core packages (`internal/room`, `internal/ws`, `internal/api`, `internal/stats`) must never import any concrete game package or branch on a game slug. All game behavior flows strictly through the `game.Plugin` interface.
5. **Bounded Memory:** Dictionaries, substring indexes, and static datasets are loaded read-only into memory once at startup and shared safely across all rooms without per-room copies.
6. **Snapshot Determinism:** Any per-match PRNG state derived from `ctx.Seed` must live inside plugin `State` and be serialized by `MarshalState` / `UnmarshalState` so checkpoints and server restarts preserve exact determinism.

---

## 3. Configuration (Environment Variables)

Spiel reads environment variables directly (no implicit `.env` auto-loading).

| Variable | Default | Purpose |
| --- | --- | --- |
| `SPIEL_ADDR` | `:8080` | HTTP/WebSocket listen address |
| `SPIEL_BASE_URL` | `http://localhost:8080` | Canonical origin (`http`/`https`) for exact WebSocket Origin checks, CSP, & invite links |
| `SPIEL_DATABASE_URL` | *(required)* | PostgreSQL connection URI |
| `SPIEL_REDIS_URL` | *(required for `serve`)* | Redis connection URI (`redis://127.0.0.1:6379/0`) |
| `SPIEL_DAILY_SALT` | *(required for `serve`)* | Persistent secret salt (`>= 32` UTF-8 bytes, e.g., `openssl rand -hex 32`) used for deterministic Daily seeds |
| `SPIEL_DATA_DIR` | *(unset: embedded)* | Optional override directory for game datasets; if explicitly set, missing/invalid files fail fast at startup |
| `SPIEL_DB_MAX_CONNS` | `10` | PostgreSQL pool cap (`2..25`) |
| `SPIEL_SESSION_TTL` | `720h` (30d) | Authenticated browser session lifetime (`> 0`) |
| `SPIEL_ROOM_IDLE_TTL` | `2h` | Auto-close idle rooms/solo sessions after this duration (`> 0`) |
| `SPIEL_RECONNECT_GRACE` | `60s` | Seat reservation window when a player disconnects mid-match (`> 0`) |
| `SPIEL_SECURE_COOKIES` | `true` | Sets `Secure` attribute on session cookies (`false` for plain HTTP local dev) |
| `SPIEL_TRUST_PROXY` | `false` | Reads real client IP from `SPIEL_REAL_IP_HEADER` when `true` |
| `SPIEL_REAL_IP_HEADER` | `X-Real-IP` | Single-IP trusted proxy header for login rate limiting |

**Startup Validation (Fail Fast):**

* `spiel serve` validates all environment variables before opening listeners: `SPIEL_DATABASE_URL`, `SPIEL_REDIS_URL`, and `SPIEL_DAILY_SALT` (`>= 32` UTF-8 bytes) must be non-empty; `SPIEL_DB_MAX_CONNS` must be within `2..25`; all duration variables must be strictly positive; `SPIEL_BASE_URL` must be a valid `http://` or `https://` URL without path, query, or fragment.
* If `SPIEL_BASE_URL` uses `https://` while `SPIEL_SECURE_COOKIES=false`, log a prominent startup warning.
* When `SPIEL_TRUST_PROXY=true`, per-request extraction of `SPIEL_REAL_IP_HEADER` (validated per request, not at startup) must resolve to a single valid IP (`netip.ParseAddr` after trimming); multi-value headers (such as comma-separated `X-Forwarded-For`) or malformed values are ignored with a warning and fall back to the socket `RemoteAddr`.

---

## 4. Modular Game Plugin Architecture

### 4.1 Backend Plugin Contract (`internal/game`)

Every game lives in `internal/games/<slug>/` and implements `game.Plugin`:

```go
type Plugin interface {
    // Static metadata rendered by the lobby & game picker
    Meta() Metadata // Slug, Name, Tagline, MinPlayers, MaxPlayers, SupportsSolo, SupportsDaily, SoloHasWinCondition, ThemeSlug

    // Declarative lobby settings rendered dynamically by the core UI
    ConfigSchema() []ConfigField // e.g., round_seconds, lives, mode ("showdown"|"elimination")
    ValidateConfig(raw json.RawMessage) (json.RawMessage, error)

    // Lifecycle & state transitions (pure/deterministic given seed & clock)
    NewMatch(ctx MatchInitContext) (Transition, error) // Seed, Players, Mode (solo|daily|multiplayer), Config, SeenIDs
    HandleAction(state State, playerID uuid.UUID, action Action, now time.Time) (Transition, error)
    OnTick(state State, now time.Time) (Transition, error)
    NextTickAt(state State) *time.Time // Returns next pending timer deadline, or nil if untimed/finished
    OnPlayerDisconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error) // Called once on forfeit (grace expiry, kick mid-match, delete, or explicit leave)
    OnPlayerReconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)  // Called on any reconnect; plugin checks its forfeited flag

    // Wire projection, completion & game-agnostic extra stats
    ViewForPlayer(state State, viewerID uuid.UUID) (json.RawMessage, error) // viewerID == uuid.Nil for spectators
    MatchResult(state State) (*MatchResult, bool)                           // Returns final scores/winners once finished
    MergeExtraStats(existing json.RawMessage, playerStats json.RawMessage) (json.RawMessage, error) // Merges spoiler-free per-game fields into user_game_stats.extra

    // Serialization for Redis snapshot persistence
    MarshalState(state State) ([]byte, error)
    UnmarshalState(data []byte) (State, error)
}

type RoomEvent struct {
    Type         string          `json:"type"`
    Payload      json.RawMessage `json:"payload,omitempty"`
    TargetUserID *uuid.UUID      `json:"-"` // nil = broadcast to all viewers (incl. spectators); non-nil = only that user's connections
}

type MatchResult struct {
    Players         []PlayerResult  `json:"players"`           // Sorted by Rank ascending
    HasWinCondition bool            `json:"has_win_condition"` // True for win/loss matches; false for endless solo runs
    Summary         json.RawMessage `json:"summary,omitempty"` // Spoiler-free aggregate metadata (never contains Krillion answers)
    UsedIDs         []string        `json:"-"`                 // Server-internal only (e.g., Wordle word or Krillion prompt IDs for solo replay); never serialized to clients or PostgreSQL
}

type PlayerResult struct {
    UserID uuid.UUID       `json:"user_id"`
    Rank   int             `json:"rank"`              // 1-indexed standard competition ranking (1, 1, 3 on ties)
    Score  int             `json:"score"`             // Game-native numeric score persisted to match_players.score
    Won    bool            `json:"won"`               // True for all tied rank-1 players when win condition is met
    Stats  json.RawMessage `json:"stats,omitempty"`   // Spoiler-free per-player breakdown
}
```

* **`Transition`** carries: updated `State`, optional `NextTickAt *time.Time` (so turnless/event-driven games like Wordle don't spin timers unnecessarily), optional lightweight `Events []RoomEvent` (e.g., sound/animation cues like `bomb_exploded`, `round_advance`, `invalid_answer`), a `SkipCheckpoint bool` flag (set for ephemeral high-frequency events like Word Bomb live typing so full match state is not rewritten to Redis; transitions with `SkipCheckpoint: true` must **not** mutate durable match state or increment the durable actor `seq` used for subscribe-before-snapshot replay), and a `Finished bool` flag.
* **Timer Scheduling Contract:** `NewMatch` returns `(Transition, error)` so initial state, events, and `NextTickAt` are produced atomically at match start. Every `HandleAction`, `OnTick`, `OnPlayerDisconnect`, and `OnPlayerReconnect` call should return the next pending `NextTickAt` in its `Transition` even when no deadline has elapsed yet (and `nil` only when no timer is active, e.g., untimed Wordle or finished match); if a transition leaves `NextTickAt` omitted, the actor falls back to `plugin.NextTickAt(state)`. After `UnmarshalState` during restart recovery, the actor invokes `OnTick(state, now)` (repeating while `NextTickAt != nil && !NextTickAt.After(now)` and `!Finished`) to advance overdue timers and schedule the resulting `NextTickAt` (or `plugin.NextTickAt(state)` if unchanged).
* **Stats & Extra-Stats Contract:** `MatchResult.HasWinCondition` and `Plugin.MergeExtraStats` keep `internal/stats` strictly game-agnostic (zero branching on `game_slug`). `MergeExtraStats` receives the user's existing `user_game_stats.extra` JSON object (or `{}`) and the player's spoiler-free `PlayerResult.Stats` JSON object, returning the updated `extra` JSON object to persist (plugins without custom `extra` fields return `existing` unchanged).
* **Event Recipient Filtering:** `RoomEvent.TargetUserID` is carried only in the server-side Pub/Sub routing envelope, never exposed as a target leak to clients. When `TargetUserID != nil`, WebSocket fan-out **must** deliver the frame solely to authenticated connections matching that `user_id` (never to other players or spectators).
* **PRNG & Disconnect Contract:** Plugins must seed any per-match PRNG solely from `ctx.Seed` and store PRNG state inside `State`. Plugins track per-player `forfeited` status internally: `OnPlayerDisconnect` marks a player forfeited (called once after `SPIEL_RECONNECT_GRACE` expires, on mid-match kick/user deletion, or on explicit `lobby.leave` mid-match), while `OnPlayerReconnect` lets an in-grace seat resume play seamlessly or keeps a post-forfeit player viewing as a spectator until the next match.
* **Registration:** A single bootstrap file (`internal/games/register.go`) registers enabled plugins into `game.Registry`. Removing or adding a game is a one-line change.

### 4.2 Frontend Plugin Contract (`web/games/<slug>/`)

Each game owns a self-contained directory containing `game.js` and `theme.css`:

```js
export default {
  slug: "krillion",
  themeClass: "theme-krillion",
  mount(containerEl, ctx) {
    // ctx provides: sendAction(type, payload), currentUser, isSpectator,
    // roomMeta, audioCue(name)
    return {
      update(viewState) {}, // Full state projection from ViewForPlayer
      event(evt) {},        // Transient animation/feedback cue
      unmount() {},         // Clean up listeners, RAF loops, timers
    };
  },
};
```

* Core shell dynamically loads `/games/<slug>/game.js` and `/games/<slug>/theme.css` on demand when entering a match or solo session, applying `data-game="<slug>"` to the root container to activate that game's bespoke visual theme cleanly.

---

## 5. Authentication, Authorization & Security

* **CLI-Only Account Provisioning:**
* `spiel user add --username <name> [--display-name "<label>"] [--admin]` (no-echo TTY password prompt; fails fast with a non-zero exit code if stdin is not a TTY rather than hanging or echoing the password; requires `SPIEL_DATABASE_URL`; `display_name` defaults to `username` and must be `1..64` UTF-8 characters; `avatar_color` is assigned deterministically from a fixed accessible palette derived from `username`)
* `spiel user passwd --username <name>` (no-echo TTY password prompt; fails fast with a non-zero exit code if stdin is not a TTY rather than hanging or echoing the password; revokes all active sessions for that user in PostgreSQL and publishes revocation to `spiel:auth:revocations` if `SPIEL_REDIS_URL` is configured)
* `spiel user delete --username <name>` (cascades user history in PostgreSQL and publishes revocation `{ user_id, reason: "delete" }` to `spiel:auth:revocations` if `SPIEL_REDIS_URL` is configured)
* `spiel user list` (requires `SPIEL_DATABASE_URL`)
* Note: `spiel user` commands require only `SPIEL_DATABASE_URL`; when `SPIEL_REDIS_URL` is also set, `passwd` and `delete` notify the running server immediately to terminate live WebSockets and clean up active rooms/solo sessions (otherwise the server also revalidates session and user existence with `expires_at > NOW()` in PostgreSQL periodically every `30s` and on every reconnect).


* **Password Hashing & Login Hardening:**
* Argon2id (`memory=32 MiB`, `iterations=3`, `parallelism=1`, 16-byte salt, 32-byte key), gated by a 2-slot concurrency semaphore with a `250ms` acquire timeout. If saturated, `POST /api/auth/login` fast-fails with `503 Service Unavailable` (`auth_busy`) and `Retry-After: 1`.
* **Password length bounds:** Require `8..128` UTF-8 bytes on `spiel user add` and `spiel user passwd`. On `POST /api/auth/login`, reject passwords `> 128` bytes immediately with `401 Unauthorized` (`invalid_credentials`) without invoking Argon2id.
* **Constant-time unknown-user defense:** When `username` does not exist, run Argon2id verification against a precomputed dummy hash (using the same cost parameters and semaphore) before returning generic `401 Unauthorized` (`invalid_credentials`) to prevent username enumeration via timing.


* **Sessions:** 32 bytes from `crypto/rand`, base64url encoded, stored as `SHA-256` hash in PostgreSQL `sessions`. Cookie name: `spiel_session`; flags: `HttpOnly; SameSite=Lax; Path=/` (plus `Secure` when `SPIEL_SECURE_COOKIES=true`).
* **Active WebSocket Revocation & Deleted-User Cleanup:** The server tracks active WebSocket connections indexed by `session_token_hash` and `user_id`, and subscribes to Redis channel `spiel:auth:revocations`.
* `POST /api/auth/logout` immediately closes all active WebSocket connections tied to that session (`4001 session_revoked`).
* Receiving a `passwd` or `delete` revocation on `spiel:auth:revocations` immediately closes all active WebSocket connections for that `user_id` (`4001 session_revoked`).
* When `reason == "delete"` (or when `30s` session revalidation discovers the user row no longer exists), the server also dispatches a control message to every affected solo and multiplayer actor: owned solo/daily Redis sessions are terminated and deleted immediately; in multiplayer rooms, the user is removed/forfeited and their `session_scores` entry is dropped as specified in Section 7.


* **CSRF & WebSocket Origin Security:**
* All mutating `/api/*` endpoints require `X-Requested-With: spiel` (missing or mismatched header returns `403 Forbidden` with code `forbidden`).
* `GET /ws` requires a valid session cookie (`401 Unauthorized` if missing/invalid/expired), requires exactly one of `room` or `solo` query parameters (`400 Bad Request` with `invalid_request` if both or neither are supplied), and strictly validates the `Origin` header before upgrading: missing, empty, or `"null"` `Origin` headers are rejected with `403 Forbidden` (`invalid_origin`). Both `Origin` and `SPIEL_BASE_URL` are parsed and must match exactly on case-insensitive `scheme`, `hostname`, and **effective port** (`80` for `http`, `443` for `https` when omitted).
* `GET /ws?solo={session_id}` additionally verifies that the authenticated session's `user_id` owns `session_id`, returning `403 Forbidden` on mismatch and `404 Not Found` if missing/expired.


* **Rate Limiting & Resource Caps:**
* Bounded per-IP token bucket on `POST /api/auth/login` (5 req/min, burst 10), capped at `10,000` tracked IPs with idle eviction after `10m`; if full with no idle entries to drop, evict the least-recently-seen entry (LRU). Exceeding the limit returns `429 Too Many Requests` with error code `rate_limited` (and optional `Retry-After` header).
* Per-connection WebSocket limits: frames `> 16 KiB` close the connection with `1009 Message Too Big`; message rates `> 20 msgs/sec` drop excess messages with WebSocket `error` (`rate_limited`).
* Per-user caps: `5` active hosted rooms (`429 Too Many Requests`, `too_many_rooms`), `5` active non-daily solo sessions (`429 Too Many Requests`, `too_many_sessions`, protecting Redis `noeviction` memory), and `3` concurrent WebSocket tabs per room or solo session (a 4th tab is rejected with `429 Too Many Requests` / `too_many_connections`).


* **Security Headers:** `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and strict CSP: `default-src 'self'; connect-src 'self' <ws-origin-from-SPIEL_BASE_URL>; img-src 'self' data:; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'` (using only the exact derived `ws://` or `wss://` origin of `SPIEL_BASE_URL`, never wildcard `ws:` or `wss:`). Note that `style-src 'self'` blocks inline `style="..."` attributes and `<style>` tags; dynamic styling in JS must use classes/stylesheets rather than `setAttribute('style', ...)`.

---

## 6. Data Model (PostgreSQL & Redis)

### 6.1 PostgreSQL (Persistent Records)

Embedded idempotent SQL migrations run automatically on startup via `schema_migrations`.

* **`users`:** `id UUID PK`, `username TEXT UNIQUE NOT NULL` (`^[a-z0-9._-]{2,32}$`), `display_name TEXT NOT NULL`, `avatar_color TEXT NOT NULL`, `password_hash TEXT NOT NULL`, `role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin','user'))` *(reserved for future web admin features; V1 provisioning is CLI-only)*, `created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`.
* **`sessions`:** `token_hash BYTEA PK`, `user_id UUID NOT NULL FK -> users ON DELETE CASCADE`, `expires_at TIMESTAMPTZ NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`. Index: `sessions(expires_at)` for periodic expired-session cleanup.
* **`matches`:** `id UUID PK`, `game_slug TEXT NOT NULL`, `mode TEXT NOT NULL CHECK (mode IN ('solo','daily','multiplayer'))`, `status TEXT NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress','finished','abandoned'))`, `room_code TEXT NULL`, `seed BIGINT NOT NULL`, `config JSONB NOT NULL`, `started_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`, `finished_at TIMESTAMPTZ NULL`, `metadata JSONB NOT NULL DEFAULT '{}'`. Indexes: `matches(game_slug, started_at DESC)`, `matches(room_code)`. *(Note: `metadata` must NEVER store unrevealed answers or Krillion answer text; `seed` is never returned by any HTTP or WebSocket API.)*
* **`match_players`:** `match_id UUID NOT NULL FK -> matches ON DELETE CASCADE`, `user_id UUID NOT NULL FK -> users ON DELETE CASCADE`, `rank INT NOT NULL`, `score INT NOT NULL`, `won BOOLEAN NOT NULL`, `stats JSONB NOT NULL DEFAULT '{}'` (spoiler-free breakdown: e.g., guesses used, max depth, max streak; never Krillion answer text), `PRIMARY KEY (match_id, user_id)`. Index: `match_players(user_id)` for `/api/stats/me`.
* **`user_game_stats`:** `user_id UUID NOT NULL FK -> users ON DELETE CASCADE`, `game_slug TEXT NOT NULL`, `games_played INT NOT NULL DEFAULT 0`, `wins INT NOT NULL DEFAULT 0`, `current_streak INT NOT NULL DEFAULT 0`, `best_streak INT NOT NULL DEFAULT 0`, `best_score INT NOT NULL DEFAULT 0`, `daily_streak INT NOT NULL DEFAULT 0`, `best_daily_streak INT NOT NULL DEFAULT 0`, `last_daily_date DATE NULL`, `extra JSONB NOT NULL DEFAULT '{}'`, `PRIMARY KEY (user_id, game_slug)`.
* **`daily_completions`:** `user_id UUID NOT NULL FK -> users ON DELETE CASCADE`, `game_slug TEXT NOT NULL`, `play_date DATE NOT NULL` (UTC date fixed at match start), `match_id UUID NOT NULL FK -> matches ON DELETE CASCADE`, `score INT NULL` (`NULL` while in progress), `status TEXT NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress','finished','abandoned'))`, `PRIMARY KEY (user_id, game_slug, play_date)`. Enforces one official daily run per UTC day per user.

**Atomic Daily Reservation & Match Persistence Transactions:**

* **Daily Start (`POST /api/solo/{slug}` with `mode: "daily"`):** Computes `play_date = now.UTC().Format("2006-01-02")` (locked for the run even if completed after UTC midnight) and generates a fresh `session_id = uuid.New()`. To eliminate Redis/PostgreSQL TOCTOU races:
  1. First writes the initial Redis solo keys (`spiel:solo:{session_id}` and `spiel:solo:{session_id}:match`, TTL `SPIEL_ROOM_IDLE_TTL`), including `current_match_id = session_id`, `current_match_seed` (the deterministic daily seed), and `current_match_started_at` (RFC3339 UTC timestamp). If Redis rejects the write or is unreachable, immediately returns `503 Service Unavailable` (`redis_unavailable`) with zero PostgreSQL rows created.
  2. Next, inside a single PostgreSQL transaction, inserts `matches` (`id = session_id`, `seed = current_match_seed`, `started_at = current_match_started_at`, `status = 'in_progress'`) and executes `INSERT INTO daily_completions (...) VALUES (...) ON CONFLICT (user_id, game_slug, play_date) DO NOTHING`.
  3. If newly inserted: commits and returns `201 Created { session_id, resumed: false }`.
  4. If a conflict occurred: rolls back the unused `matches` row, deletes the unused `session_id` Redis keys (best-effort; TTL cleans up if delete fails), and reads the existing `daily_completions` row (`existing_match_id`, `status`):
     * If `status IN ('finished', 'abandoned')`: returns `409 Conflict` (`daily_already_completed` or `daily_abandoned`).
     * If `status = 'in_progress'`: checks Redis for both `spiel:solo:{existing_match_id}` and `spiel:solo:{existing_match_id}:match`. If Redis returns a connectivity/server error (not missing key), returns `503 Service Unavailable` (`redis_unavailable`) **without** marking the daily run abandoned. If both keys exist, returns `200 OK { session_id: existing_match_id, resumed: true }`. If either key is definitively missing (e.g., Redis wipe/idle expiration), atomically updates `daily_completions` (`score = 0, status = 'abandoned' WHERE status = 'in_progress'`) and `matches` (`status = 'abandoned', finished_at = NOW() WHERE status = 'in_progress'`) in one transaction and returns `409 Conflict` (`daily_abandoned`).
* **Match Completion (Idempotent & Delete-Safe):** Each match is assigned a `current_match_id` (UUID), `current_match_seed` (`int64`), and `current_match_started_at` (RFC3339 UTC timestamp) stored in Redis room/solo metadata when transitioning to `playing` (for daily runs, `current_match_id` equals the reserved `matches.id`). On any finished match (`solo`, `daily`, or `multiplayer`), persist inside **one PostgreSQL transaction**:
  1. **Idempotency check:** For pre-reserved daily runs, update `matches` `WHERE id = $1 AND status = 'in_progress'`; for solo/multiplayer, `INSERT INTO matches (id, ..., seed, started_at, ...) VALUES ($1, ..., $current_match_seed, $current_match_started_at, ...) ON CONFLICT (id) DO NOTHING`. If zero rows were affected (already persisted before a crash between DB commit and updating Redis to `postmatch`), commit as a no-op without re-incrementing `user_game_stats`.
  2. **Deleted-user guard:** Execute `SELECT id FROM users WHERE id = ANY($1) FOR KEY SHARE` over all `user_id`s in `MatchResult.Players`. Taking `FOR KEY SHARE` prevents a concurrent `spiel user delete` from deleting those rows before the transaction commits, eliminating FK `23503` rollbacks. Any `user_id` absent from the result set (already deleted) is excluded from `match_players`, `daily_completions`, and `user_game_stats` upserts so all remaining players' results, wins, and streaks commit atomically (preserving the plugin-computed `rank`, `score`, and `won` values for surviving players). If zero surviving `user_id`s remain, roll back the transaction (leaving no orphaned `matches` row with zero `match_players`) and close the session cleanly.
  3. Insert surviving `match_players` rows, update `daily_completions` (`score`, `status = 'finished'` for daily), and upsert `user_game_stats` (calling `Plugin.MergeExtraStats` for `extra`).

**Win, Score & Streak Update Rules:**

* `games_played` increments by `1` for every finished match in which the user participated as an active player (including mid-match forfeits, excluding spectators).
* `best_score = max(best_score, match_players.score)` for every finished match. *(Note: V1 tracks a single all-mode `best_score` per `(user_id, game_slug)`; for games whose modes use different score scales, `GET /api/leaderboard/{slug}` compares raw `match_players.score` values without mode normalization.)*
* **Win definitions (`match_players.won`):**
  * *Wordle (Solo / Daily):* `true` iff solved within 6 guesses.
  * *Wordle (Multiplayer):* `true` iff `rank == 1` and solved (`score > 0`).
  * *Krillion (Solo / Daily):* `true` iff total score `>= 350` (avg `>= 50` pts / `500 m` per prompt).
  * *Krillion (Multiplayer):* `true` iff `rank == 1` and `score > 0` (all tied rank-1 players win).
  * *Word Bomb (Solo Survival):* `false` (endless survival; `MatchResult.HasWinCondition == false`; records `best_score` = words survived and `extra.best_word_streak` via `MergeExtraStats`).
  * *Word Bomb (Multiplayer):* `true` iff `rank == 1` (last survivor / tied top survivors).
  * *Higher / Lower (Solo Endless):* `false` (endless chain; `MatchResult.HasWinCondition == false`; records `best_score` = longest streak).
  * *Higher / Lower (Multiplayer Showdown / Elimination):* `true` iff `rank == 1` (and in Showdown, `score > 0`).
* **`wins`, `current_streak`, `best_streak`:** Updated strictly when `MatchResult.HasWinCondition == true` (never by checking `game_slug`). On `won == true`, `wins += 1`, `current_streak += 1`, `best_streak = max(best_streak, current_streak)`; else `current_streak = 0`. When `MatchResult.HasWinCondition == false` (endless solo runs), `wins`, `current_streak`, and `best_streak` remain unchanged.
* **`daily_streak`, `best_daily_streak`:** Updated only on `mode = 'daily'` completions (`status = 'finished'`) using the run's locked UTC `play_date`: if `last_daily_date >= play_date`, leave `daily_streak`, `best_daily_streak`, and `last_daily_date` unchanged (prevents an out-of-order late finish across UTC midnight from resetting a newer day's streak); if `last_daily_date == play_date - 1 day`, `daily_streak += 1`; otherwise `daily_streak = 1`. When updated, set `best_daily_streak = max(best_daily_streak, daily_streak)` and `last_daily_date = play_date`.

### 6.2 Redis (Ephemeral Real-Time State & Pub/Sub)

All keys live under the `spiel:` prefix with explicit TTLs refreshed on every state mutation and active presence heartbeat (`sliding TTL = SPIEL_ROOM_IDLE_TTL`). Redis runs with `maxmemory-policy noeviction` so live game state is never silently evicted.

* **Multiplayer Room Keys:**
  * `spiel:room:{code}` (JSON, TTL `SPIEL_ROOM_IDLE_TTL`): Room metadata (`host_id`, `status` = `lobby|playing|postmatch`, `selected_game`, `game_config`, `current_match_id`, `current_match_seed` (`int64`, server-internal only; never exposed to clients), `current_match_started_at` (RFC3339 UTC timestamp), `session_scores` map, `next_join_seq`, `seq`, `created_at`). `current_match_id`, `current_match_seed`, and `current_match_started_at` are set when transitioning to `playing`. Allocated atomically via `SET NX` using `crypto/rand` over the 31-character unambiguous alphabet (up to 10 collision retries, returning `503` if exhausted).
  * `spiel:room:{code}:players` (Hash, TTL `SPIEL_ROOM_IDLE_TTL`): Seat state per `user_id` (`status`: `connected|reconnecting|spectating|forfeited`, `ready`, `join_seq`, `disconnected_at`, `tab_count`).
  * `spiel:room:{code}:kicks` (Hash, TTL `SPIEL_ROOM_IDLE_TTL`): `user_id -> kick_expires_at` (`5m` rejoin block after host kick).
  * `spiel:room:{code}:match` (Bytes, TTL `SPIEL_ROOM_IDLE_TTL`): Serialized plugin match state checkpointed on each transition where `SkipCheckpoint == false`.
  * `spiel:room:{code}:events` (Pub/Sub channel): Internal server envelope `{ seq, ephemeral, target_user_id, personal_streaks, message }` decoupling room actors from WebSocket writer loops (`personal_streaks` is an optional server-internal `user_id -> streak` map stripped before client delivery and injected per-player as `updated_personal_streak` on `match.finished`).
* **Solo & Daily Keys:**
  * `spiel:solo:{session_id}` (JSON, TTL `SPIEL_ROOM_IDLE_TTL`): `{ user_id, game_slug, mode ('solo'|'daily'), play_date, status, config, current_match_id, current_match_seed, current_match_started_at, seen_ids, seq, created_at, updated_at }`. `current_match_seed` (`int64`, server-internal only; never exposed to clients) and `current_match_started_at` (RFC3339 UTC timestamp) are set when transitioning to `playing`. For daily runs, `session_id` and `current_match_id` equal the reserved `matches.id` (and `seen_ids` is unused). For `mode == 'solo'`, `current_match_id`, `current_match_seed`, and `current_match_started_at` are regenerated on each replay and `seen_ids` tracks server-internal previously used IDs from `MatchResult.UsedIDs` (never exposed to clients or persisted in PostgreSQL).
  * `spiel:solo:{session_id}:match` (Bytes, TTL `SPIEL_ROOM_IDLE_TTL`): Serialized plugin match state checkpointed on each transition where `SkipCheckpoint == false`.
  * `spiel:solo:{session_id}:events` (Pub/Sub channel): Same envelope format as rooms (supports multi-tab sync and seamless reconnect).
* **Auth Revocation Channel:**
  * `spiel:auth:revocations` (Pub/Sub channel): `{ user_id, reason }` published by `spiel user passwd` / `spiel user delete`.
* **Subscribe-Before-Snapshot Ordering:** Every durable state/event message carries a monotonic actor `seq` (`uint64`; transitions with `SkipCheckpoint: true` emit `ephemeral: true` and must neither mutate durable match state nor increment durable `seq`, and are never replayed or checkpointed). On WebSocket connect/reconnect, the server **subscribes to the Pub/Sub channel first**, buffers incoming envelopes, reads the actor snapshot (`snapshot_seq`), sends the snapshot to the client, then flushes buffered envelopes where `ephemeral == true || seq > snapshot_seq`.
* **Redis Outage / OOM Behavior:** When Redis rejects writes (e.g., `noeviction` OOM) or is unreachable, new room creations, solo/daily starts, and match starts return `503 Service Unavailable` (`redis_unavailable`); active room transitions fail with WS `error` (`redis_unavailable`) without advancing uncheckpointed state; `/healthz` returns `503`.
* **Restart Recovery:** On `spiel serve` restart with Redis intact, rooms and solo sessions are scanned (`SCAN`, never `KEYS`) and rehydrated via `UnmarshalState`, restoring `current_match_id`, `current_match_seed`, and `current_match_started_at` so match completion persistence accurately populates `matches.id`, `matches.seed`, and `matches.started_at`. In multiplayer rooms (`spiel:room:{code}:players`), any seat previously marked `connected` is transitioned to `reconnecting` with `disconnected_at = now` and `tab_count` reset to `0` so players receive a full `SPIEL_RECONNECT_GRACE` window instead of staying stuck as `connected` or immediately forfeiting. Disconnected `in_progress` solo and daily sessions are **exempt** from the `SPIEL_RECONNECT_GRACE` forfeit/abandon timers and remain resumable until `SPIEL_ROOM_IDLE_TTL` expires. Each active actor invokes `OnTick(state, now)` (repeating while `NextTickAt != nil && !NextTickAt.After(now)` and `!Finished`) to advance overdue timers and schedule the resulting `NextTickAt` (falling back to `plugin.NextTickAt(state)` if needed). Match completion persistence is idempotent via `current_match_id` so a crash between PostgreSQL commit and updating Redis to `postmatch` cannot double-increment `user_game_stats`. If Redis was flushed or a snapshot fails `UnmarshalState`, the corrupted ephemeral room key is discarded (`room_not_found` on reconnect); for an affected in-progress daily run, the next start attempt transitions it to `abandoned` as specified in Section 6.1.

---

## 7. Room, Lobby & Solo Lifecycle

### Room Codes & Lobby Flow

* Creating a room generates a 4-character unambiguous uppercase code via `crypto/rand` (excluding `0/O`, `1/I/L`, e.g., `K7QM`) allocated atomically via Redis `SET NX`.
* Each seat receives a monotonic `join_seq` (`uint64`) on join (never reused) for deterministic host migration.
* **Persistent Multi-Game Lobby:**
* Inside one room, the host selects any registered game (`lobby.select_game`), adjusts its schema-driven settings, and clicks **Start Match** (`lobby.start`).
* Players may optionally toggle ready (`lobby.set_ready`); host start enforces `MinPlayers <= active_players <= MaxPlayers` for the selected game plugin (`active_players` counts `connected` and `reconnecting` seats within grace, excluding `spectating` and `forfeited`). Maximum total room occupancy (players + spectators) is `16` users; additional joiners receive `room_full`.
* After a match ends, players land on the **Match Summary & Session Scoreboard** (running points earned across all games played in that room). The host can hit **Play Again** (`lobby.start`) or **Switch Game** (`lobby.select_game`) or **Return to Lobby** (`lobby.return_to_lobby`) without kicking anyone out.


* **Cross-Game Session Scoreboard Formula:** Computed strictly by the core Room Manager (game-agnostic) after each multiplayer match (`N >= 2` active players) using `MatchResult.Players`:
  * `base_points = max(0, N - Rank + 1)` (standard competition ranking `1, 1, 3` on ties)
  * `win_bonus = 1` if `Won == true`, else `0`
  * `session_points_delta = base_points + win_bonus` (e.g., in a 4-player match: 1st = `5`, 2nd = `3`, 3rd = `2`, 4th = `1`; tied 1st with `Won == true` both earn `5`, next player earns `2`).
  * Session scores accumulate in `spiel:room:{code}` until the room closes.
* **Host Migration (All Room States):** Applies in `lobby`, `playing`, and `postmatch`. If the current host sends `lobby.leave` or exceeds `SPIEL_RECONNECT_GRACE` (`60s`) while disconnected, host privileges transfer automatically to the remaining `connected` active player (`spectating` and `forfeited` excluded) with the **lowest `join_seq`** (longest-connected). If none are connected, migrate to the `reconnecting` active player with the lowest `join_seq` pending grace expiry. During `playing`, if no active `connected` or `reconnecting` players remain, `spectating` or `forfeited` seats are eligible as a fallback (preferring `connected` over `reconnecting`, lowest `join_seq`) so remaining viewers retain a host.
* **Kick Policy:** Kicking a player (`lobby.kick`, host only, non-self) closes all of that user's WebSocket tabs for the room (`4003 kicked`) and records a **`5m`** rejoin block in `spiel:room:{code}:kicks`. If kicked mid-match while active and non-forfeited, the room actor immediately invokes `OnPlayerDisconnect(state, targetUserID, now)` (forfeit) rather than waiting out the `60s` grace window.
* **Deleted-User Removal (`spiel user delete`):** When a `reason == "delete"` revocation arrives on `spiel:auth:revocations` (or `30s` revalidation detects the user row no longer exists), the server removes the user from `spiel:room:{code}:players`, drops their `session_scores` and `kicks` entries, runs host migration if they were host, and invokes `OnPlayerDisconnect(state, userID, now)` once if `status == 'playing'` and they were an active non-forfeited player. Any solo/daily Redis session owned by the deleted user is terminated and deleted immediately. (If a race still leaves a deleted `user_id` in `MatchResult.Players`, Section 6.1's `FOR KEY SHARE` guard excludes it so remaining players' results commit atomically.)
* **Disconnect, Multi-Tab & Reconnect:**
* All tabs belonging to the same `user_id` share one seat (max `3` tabs per user per room/session). The seat transitions to `reconnecting` only when **all** tabs for that user close.
* During `SPIEL_RECONNECT_GRACE` (`60s`), `OnPlayerDisconnect` is **not** called. Reconnecting within grace restores the seat to `connected`, calls `OnPlayerReconnect`, and pushes a fresh `ViewForPlayer` snapshot.
* Exceeding `SPIEL_RECONNECT_GRACE` (or sending `lobby.leave` mid-match in `mode == 'multiplayer'`) calls `OnPlayerDisconnect` once, marking the player `forfeited` in plugin state (forfeits active turn/eliminates in turn-based games; freezes score in simultaneous games). If a forfeited player returns before the match ends, `OnPlayerReconnect` is invoked and the player watches as a spectator using `ViewForPlayer(state, uuid.Nil)` (ensuring hidden targets like the Wordle solution are never revealed early to a forfeited player) until the next match.
* **All-Disconnected Mid-Match (Multiplayer Only):** In `mode == 'multiplayer'`, if every active player disconnects during `playing`, the actor stays alive for `SPIEL_RECONNECT_GRACE` (`60s`). If zero players reconnect before expiry, the match is terminated as `abandoned` (no wins awarded; recorded with `status = 'abandoned'`) and the empty room closes. **Solo and Daily sessions (`mode == 'solo'` and `mode == 'daily'`) are explicitly exempt** from this `60s` abandon rule and from the `60s` `OnPlayerDisconnect` forfeit rule (see Solo & Daily Mode below).


* **Late Joiners:** Joining a room while `status == 'playing'` places the user in `spectating` mode with live spoiler-free updates (`ViewForPlayer(state, uuid.Nil)`), automatically promoting them to an active player when the match ends or returns to lobby.

### Solo & Daily Mode

* Solo and Daily sessions run through the **exact same `game.Plugin` interface** (a single-player private room actor without a public room code), ensuring zero duplicated game logic and automatic stats/streak recording.
* **Solo & Daily Disconnect and Leave Policy:** Both `mode == 'solo'` and `mode == 'daily'` are **exempt** from the multiplayer `60s` `SPIEL_RECONNECT_GRACE` forfeit and All-Disconnected Mid-Match abandon rules (including after `spiel serve` restarts, where no client is connected immediately). Disconnected `in_progress` solo and daily sessions remain checkpointed in Redis and resumable until `SPIEL_ROOM_IDLE_TTL` expires (for timed games like Krillion or Word Bomb, the actor's server-side `OnTick` deadlines continue advancing against wall-clock `now`, and any finished match persists normally; untimed games like Wordle remain paused until the player returns). For `mode == 'daily'`, Redis key loss or TTL expiry transitions `daily_completions` and `matches` to `abandoned` on the next start attempt as defined in Section 6.1. On explicit `lobby.leave`:
  * `mode == 'daily'`: closes only the client's WebSocket tab(s) and leaves the session checkpointed and resumable until `SPIEL_ROOM_IDLE_TTL` expires (does **not** call `OnPlayerDisconnect` and does **not** mark `daily_completions` or `matches` as `abandoned`). Explicit `spiel user delete` still terminates and deletes the session immediately.
  * `mode == 'solo'`: closes the session and deletes its Redis keys immediately (no match is persisted if still `in_progress`), freeing a slot under the user's 5-session cap.
* **Solo Replay (`mode == 'solo'`):** After a Solo Unlimited match reaches `postmatch`, the owning user may send `lobby.start` to begin a new match in the same session using a fresh `crypto/rand` seed, a fresh `current_match_id`, and `MatchInitContext.SeenIDs` populated from prior matches' internal `MatchResult.UsedIDs` (stored in Redis `spiel:solo:{session_id}.seen_ids`). When all words/prompts are exhausted, the plugin clears/reshuffles the pool and begins a fresh cycle. `mode == 'daily'` rejects `lobby.start` in `postmatch` with `invalid_room_state`.

---

## 8. V1 Game Specifications

### 8.1 Wordle (`wordle`)

* **Core Rules:** Standard 5-letter English word, 6 guesses max. Two-pass exact evaluation (greens locked first, yellows capped strictly by remaining unmatched occurrences of each letter in the target word). Invalid guesses (wrong length, non-ASCII alpha, or not in the combined valid-guess dictionary) return a private `invalid_word` event and **do not** consume a guess.
* **Modes:**
* *Solo Daily:* Deterministic seed derived from the first 8 bytes (big-endian, masked to non-negative `int64`: `uint64 & math.MaxInt64`) of `HMAC-SHA256(key = SPIEL_DAILY_SALT, message = "wordle:" + play_date_utc)`. Selects deterministically from the sorted `answers.txt` list; 1 run per UTC day recorded in `daily_completions`.
* *Solo Unlimited:* Random word per match, non-repeating across `lobby.start` replays within the current solo session via `MatchInitContext.SeenIDs` / `MatchResult.UsedIDs` (reshuffles when all words are exhausted).
* *Multiplayer Race (2-12 players):* Everyone solves the exact same hidden word simultaneously. Configurable round time cap (default `3m` / `180s`, range `60..600s`, optional `none`). The match ends immediately once all active non-forfeited players finish (solved or 6 guesses exhausted) or the time cap expires.


* **Solution Reveal Boundary:** The target word is **omitted** from `ViewForPlayer` while the viewer is actively guessing (and from spectator views `viewerID == uuid.Nil`, including forfeited players, while the match is in progress). In Solo modes it is revealed once the run finishes (solved or 6 guesses exhausted). In Multiplayer it is revealed to a player once that player finishes (solved or 6 guesses exhausted), and to everyone/spectators once the match ends.
* **Live Multiplayer Feed:** Players see opponents' real-time miniature 5x6 grids showing **only colored tiles** (green/yellow/gray), never letters, plus solved/failed badges.
* **Scoring & Ranking:** Persisted numeric score is `(7 - guesses_used) * 100` when solved (`600` for 1 guess down to `100` for 6 guesses), and `0` when unsolved/failed/timed out. Ranking order: solved (`score > 0`) beats unsolved -> highest `score` (fewest guesses) -> fastest `solve_duration_ms` -> **unsolved tie-break:** largest union of distinct green letter positions achieved across all guesses -> largest union of distinct green+yellow letter positions achieved across all guesses -> exact tie (equal `rank`; `won = false` for unsolved players).
* **Dataset:** Bundled curated answer list (`wordle/answers.txt`, ~2,300 common 5-letter words) + expanded valid-guess dictionary (`wordle/guesses.txt`, ~12,000+ 5-letter words).

### 8.2 Krillion (`krillion`)

* **Core Rules:** A 7-prompt trivia dive where the goal is to submit a *valid* yet *obscure* answer for each prompt to descend deeper into the ocean.
* **Pacing & Reveal Timing:** Applies to **both Solo and Multiplayer** modes. Configurable per-prompt timing (for `mode = 'daily'`, client-supplied `config` is ignored so daily leaderboard runs enforce uniform server defaults); default **3-second prompt preview** (configurable `0..5s`, input locked so everyone reads fairly; submissions during preview are rejected with a private `invalid_answer` event (`TargetUserID = &playerID`) without consuming an attempt or starting the `750ms` cooldown) followed by a **25-second active timer** (configurable `15..60s`). First accepted valid answer locks in the player for the round. When all active non-forfeited players lock in (or exhaust their attempt cap), the round **advances immediately** to the **`reveal` phase** (`4s` auto-advance pause in Multiplayer; `4s` auto-advance or manual `next_round` intent in Solo).
* **Anti-Probing Rate Limit & Feedback Withholding:** Enforced inside `HandleAction` using the authoritative server `now` clock:
  * Raw answer length cap: reject submissions exceeding `120` UTF-8 bytes before normalization or Levenshtein matching, returning a private `invalid_answer` event without consuming an attempt.
  * Per-player per-prompt submission cooldown: **`750ms`** minimum between attempts (attempts during cooldown return a private `rate_limited` event without consuming an attempt).
  * Per-player per-prompt attempt cap: **`8` attempts** maximum. Exhausting 8 invalid attempts locks the player as `Miss` for that prompt.
  * During active guessing, invalid guesses return a private `invalid_answer` event (`TargetUserID = &playerID`). On a valid lock-in, the player sees only `{ locked: true }` and their own echoed raw input; **rarity tier name, points, depth added, collision boolean, and updated total score are strictly withheld until the `reveal` phase**.
* **Rarity Tiers & Depth Scoring:** Each valid answer in a prompt's static dataset carries a pre-scored familiarity tier (`1 point = 10 meters`, max `700 pts` / `7,000 m`):

| Tier | Points | Depth Added | Meaning |
| --- | --- | --- | --- |
| **Miss** | `0` | `+0 m` | No valid answer before timer expired or attempt cap reached |
| **Plankton** | `10` | `+100 m` | Most obvious, first-instinct answer |
| **Too Clever** | `15` | `+150 m` | Popular "go-to obscure" pick everyone thinks is clever |
| **Schooler** | `30` | `+300 m` | Common secondary answer |
| **Rare** | `60` | `+600 m` | Uncommon, thoughtful pick |
| **Deep Cut** | `85` | `+850 m` | Obscure, specific knowledge |
| **One in a Krillion** | `100` | `+1,000 m` | Deepest valid niche answer |

* **Normalization & Anti-Exploit Fuzzy Matching:**
  1. **Normalization (applied symmetrically to player input, canonical names, and aliases):** Unicode NFKC normalize, then NFD decompose and strip `unicode.Mn` combining marks/diacritics (NFKC alone does not decompose precomposed characters such as `e` with acute accent), lowercase, remove apostrophes (`'`/`’`), replace other non-alphanumeric punctuation/symbols (anything not matching `unicode.IsLetter` or `unicode.IsDigit`) with a single space, collapse runs of whitespace to one space, trim. Strip a single leading article (`the `, `a `, `an `) **only if** the remaining string is non-empty. Reject empty normalized results.
  2. **Length thresholds:** Measured **after** full normalization (including article stripping) in Unicode runes on the **normalized candidate canonical/alias string** (not player input), so longer inputs cannot fuzzy-match `< 6`-rune entries.
  3. **Standard fuzzy tiers (`Plankton`, `Too Clever`, `Schooler`, `Rare`):** Exact normalized canonical or alias match required for `< 6` runes; standard Levenshtein distance `<= 1` allowed for `6..10` runes; standard Levenshtein distance `<= 2` allowed for `>= 11` runes.
  4. **Protected niche tiers (`Deep Cut`, `One in a Krillion`):** **Exact normalized canonical or alias match only** (Levenshtein distance `0`; zero fuzzy matching permitted) so typos or random strings never snap into 85- or 100-point answers.
  5. **Deterministic tie-breaking:** If a normalized input matches multiple canonical entities, choose in strict order: (a) exact canonical/alias match (`distance == 0`) over fuzzy (`distance > 0`), (b) shortest Levenshtein distance, (c) **lowest** tier points (never elevate tier on tie), (d) lexicographically smallest `canonical_id`.


* **Multiplayer Mode (2-12 players):**
* Simultaneous 7-prompt dive on identical prompts.
* **Collision Penalty:** When a round reveals, any two or more players who resolved to the **same `canonical_id`** receive a **50% collision penalty rounded down on points** (not meters): e.g., `Too Clever` `15 -> 7 pts` (`70 m`), `Deep Cut` `85 -> 42 pts` (`420 m`), `Plankton` `10 -> 5 pts` (`50 m`), plus a `Collision` boolean on that round.
* **Ranking:** Highest total post-collision points -> most non-Miss rounds -> highest single-round post-collision score -> exact tie (equal `rank`; all tied rank-1 players win if `score > 0`).


* **Modes:** *Solo Daily* (7 distinct prompts selected from loaded prompts **sorted by `id` ascending** before applying the daily seed, so pack file layout never changes the daily dive; seeded by `HMAC-SHA256(key = SPIEL_DAILY_SALT, message = "krillion:" + play_date_utc)` taking first 8 bytes big-endian `& math.MaxInt64`), *Solo Unlimited* (random non-repeating prompt IDs across `lobby.start` replays within the current solo session via `MatchInitContext.SeenIDs` / `MatchResult.UsedIDs`, reshuffling when exhausted), and *Multiplayer Dive*.
* **STRICT ZERO-ANSWER-DISCLOSURE INVARIANT (MANDATORY):**
* Krillion **must never display, reveal, or expose valid answers, top-tier ("One in a Krillion") answers, answer pools, or other players' submitted answer strings** during a round, after a round, at match end, in match history, in `match_players.stats`, in share summaries, in logs, or in any HTTP/WebSocket payload.
* The client **only** receives: prompt text, timer/phase state, lock-in booleans during active guessing, and (once revealed) each player's earned **tier name**, **points / depth**, and **collision boolean** (plus the individual player's *own* typed input echoed back only to themselves).
* Prompts stay unspoiled forever so categories remain replayable across sessions and friends.


* **Dataset:** Static pre-built JSON packs (`krillion/*.json`) containing curated open-ended prompts with pre-tiered canonical entries and aliases.

### 8.3 Word Bomb (`wordbomb`)

* **Core Rules:** High-pressure turn-based survival game. On your turn, a ticking bomb displays a 2- or 3-letter fragment (e.g., `STR`, `ION`, `QU`). Submit any valid English dictionary word containing that substring (case-insensitive) that has **not been used earlier in the match** before the fuse runs out. Submitting the exact fragment itself is accepted **only if** it is a valid unused word in the dictionary. Words used by eliminated players remain burned for the rest of the match.
* **Turn Mechanics & Escalation:**
* Turn order is shuffled deterministically from `ctx.Seed` at match start and advances clockwise skipping eliminated players.
* Configurable starting lives (default `3`, max `3`) and starting fuse duration `initial_fuse_ms` (default `10000ms`, range `6000..15000ms`).
* **Fuse decay formula:** For 0-indexed completed turn count `turn_index` (incremented on every completed turn, both accepted words and fuse explosions/timeouts), `fuse_ms = max(3500, initial_fuse_ms - turn_index * 250)`.
* Typing emits live keystrokes (draft capped at `64` ASCII chars, throttled `~10 Hz`, emitted with `SkipCheckpoint: true` so full match snapshots are not written to Redis) so everyone watches the active player panic in real time.
* **Bonus Life Bar:** Each player tracks a 21-letter alphabet checklist (`A-Z` excluding `Q, V, X, Y, Z`; configurable to full 26). Every letter used in accepted answers lights up; clearing the entire set restores `+1` life (capped at max `3`) and **resets the checklist even if the player is already at max lives**.
* **Fragment Fairness & Exhaustion Fallback:** Fragments are drawn from a startup-precomputed index guaranteeing at least `min_candidates` (default `50` easy / `20` normal / `8` hard) unused valid words remain. If no fragment satisfies `min_candidates`, fall back to `>= 5` unused words, then `>= 1` unused word; if zero unused words remain across the entire dictionary, end the match cleanly with all surviving players tied at rank 1. If a player fails a turn, the bomb explodes (`-1` life) and a fresh fragment is dealt to the next player.


* **Modes & Ranking:**
* *Solo Survival:* Starts with `3` lives (max `3`, same fuse decay and bonus checklist rules). Ends at `0` lives; `score` = total accepted words, `MatchResult.HasWinCondition = false`, and `MergeExtraStats` updates `user_game_stats.extra.best_word_streak = max(existing, playerStats.best_word_streak)` (where `best_word_streak` is the longest consecutive run of accepted words without a bomb explosion).
* *Multiplayer (2-8 players):* Turn-based elimination. Persisted `PlayerResult.Score` = `accepted_words` (matching Solo Survival's scale). Ranking: reverse elimination order (last survivor = rank 1) -> highest `lives_remaining` -> most accepted words -> exact tie (equal `rank`).


* **Dataset:** Bundled comprehensive English word list (`wordbomb/words.txt`, e.g., ENABLE / SCOWL-derived, ~100k-170k lowercase alphabetic words, pre-indexed by 2- and 3-letter substrings at startup).

### 8.4 Higher / Lower (`higherlower`)

* **Core Rules:** Compare two entities on a numeric attribute (e.g., country population, mountain elevation, movie release year, city population, animal top speed, landmark height). Item A's value is shown; Item B's numeric value is **hidden during guessing** and revealed only in the `reveal` phase. Predict whether Item B's value is **Higher** or **Lower** (exact ties always count as correct).
* **Category & Pair Progression Rules:**
* Lobby allows choosing `Mixed` (all decks) or a specific deck (e.g., `World Cities`, `Countries`, `Peaks & Geography`, `Cinema`, `Science & Space`).
* **Same-Deck Pairing (Mandatory):** In `Mixed` mode, each round selects a deck uniformly at random from all loaded decks via the match PRNG, and every pair `(Item A, Item B)` must be drawn from that **same deck and metric** with `A.id != B.id` (never cross-deck comparisons).
* **Pair Progression:** Single-deck *Solo Endless* chains (`Item B` of round `r` becomes `Item A` of round `r + 1`). *Mixed Endless*, *Showdown*, and *Elimination* draw independent same-deck pairs `(A, B)` each round.
* **Deck Exhaustion Fallback:** When all items in a deck have been used without repeat in Endless or Elimination, reshuffle the deck deterministically using the match PRNG (excluding the immediately preceding item(s) to prevent back-to-back repeats).
* **Reveal Timing & Early Advance:** In Multiplayer, when all active players lock in (or timer expires), the round **advances immediately** to the `reveal` phase (`3s` auto-advance pause). In Solo Endless, revealing lasts `1.5s` (or advances immediately on a `next_round` intent).


* **Modes, Scoring & Ranking:**
* *Solo Endless:* Chain consecutive correct guesses until first miss; `score` = longest consecutive correct chain, `MatchResult.HasWinCondition = false`.
* *Multiplayer (2-12 players):* Configurable `round_ms` (default `10000ms`, range `5000..20000ms`) shared by both Showdown and Elimination. Picks with `elapsed_ms > round_ms` are rejected as timeouts (`0` pts) rather than clamped to `100` pts.
  * *Showdown (default):* 10 simultaneous timed rounds on identical pairs. Scoring per correct pick at `elapsed_ms`: `100 + floor(50 * max(0, round_ms - elapsed_ms) / round_ms)` (`100..150` pts; wrong/timeout = `0`). Ranking: highest total score -> most correct answers -> lowest sum of `elapsed_ms` across correct picks -> exact tie (equal `rank`; tied rank-1 players win if `score > 0`).
  * *Elimination:* Simultaneous timed rounds where a wrong answer or timeout knocks you out; continues until 1 survivor remains (if everyone misses on the same round, all remaining players survive into a sudden-death next round). A player eliminated in round `r` records `rounds_survived = r - 1` (0 if eliminated in round 1); surviving players at match end record `rounds_survived = total_rounds_played`. Persisted `PlayerResult.Score` = `correct_picks * 100 + cumulative_speed_bonus` (using the same `floor(50 * max(0, round_ms - elapsed_ms) / round_ms)` speed bonus per correct pick as Showdown). Ranking: highest `rounds_survived` -> highest `cumulative_speed_bonus` on correct picks -> exact tie (equal `rank`).


* **Dataset:** Static pre-built JSON packs (`higherlower/*.json`).

### 8.5 Static Dataset Schemas & Startup Validation

When `SPIEL_DATA_DIR` is set, all datasets are loaded exclusively from `SPIEL_DATA_DIR` and missing or invalid files **fail fast at startup** (no silent fallback to embedded assets). When unset, embedded datasets are used.

* **`wordle/answers.txt` & `wordle/guesses.txt`:** One lowercase ASCII 5-letter word (`^[a-z]{5}$`) per line (blank lines ignored, deduplicated). Minimum: `>= 365` answers; combined guess set `>= len(answers)`.
* **`krillion/*.json`:** Pack object `{ "pack_id": string, "title": string, "prompts": [ { "id": string, "text": string, "category": string, "entries": [ { "canonical_id": string, "canonical": string, "aliases": string[], "tier": "plankton"|"too_clever"|"schooler"|"rare"|"deep_cut"|"krillion" } ] } ] }`. Validation: unique `pack_id` across packs, unique prompt `id`s, `>= 7` prompts total, `>= 1` entry per prompt, valid tier enums, unique `canonical_id` per prompt, non-empty normalized `canonical`/aliases, and no duplicate exact normalized string mapped to different `canonical_id`s within the same prompt.
* **`wordbomb/words.txt`:** One lowercase ASCII alphabetic word (`^[a-z]{2,}$`) per line (deduplicated). Minimum: `>= 10,000` words.
* **`higherlower/*.json`:** Deck object `{ "deck_id": string, "title": string, "metric_label": string, "unit": string, "source": string, "items": [ { "id": string, "name": string, "subtitle": string, "value": number } ] }`. Validation: `>= 1` deck, unique `deck_id` across decks, `>= 20` items per deck, unique item `id`s within each deck, non-empty `name`/`metric_label`, and finite numeric `value` (no `NaN`/`Inf`).

---

## 9. HTTP & WebSocket API Contract

### REST Endpoints

| Method | Path | Auth | Behavior |
| --- | --- | --- | --- |
| `POST` | `/api/auth/login` | Public | `{ username, password }` → sets session cookie, returns `{ user }`; rate-limited per IP (`429 rate_limited`, optional `Retry-After`) |
| `POST` | `/api/auth/logout` | Auth | Revokes session, clears cookie (`204`) |
| `GET` | `/api/auth/me` | Auth | Returns `{ id, username, display_name, avatar_color, role }` |
| `GET` | `/api/games` | Auth | Lists registered game plugins (`Meta()` + `ConfigSchema()`) |
| `GET` | `/api/stats/me` | Auth | Per-game personal stats, streaks, daily completion flags, recent matches (`limit`, default `20`, max `50`; never exposes `seed` or Krillion answers) |
| `GET` | `/api/leaderboard/{slug}` | Auth | Private group leaderboard sorted by raw `best_score DESC, wins DESC, best_streak DESC` (no cross-mode normalization in V1; `404 not_found` for unknown slug; never exposes `seed`) |
| `POST` | `/api/rooms` | Auth | Creates a persistent multiplayer room (max `5` active hosted rooms/user; `429 too_many_rooms` otherwise) → `{ code }` |
| `GET` | `/api/rooms/{code}` | Auth | Normalizes `{code}` to uppercase, validates room existence, and returns lobby preview |
| `POST` | `/api/solo/{slug}` | Auth | Starts or resumes a solo/daily match (`{ mode: "solo"|"daily", config }`). Returns `404 not_found` for unknown slug, `400 unsupported_mode` for invalid/unsupported `mode`, `429 too_many_sessions` when active non-daily solo cap (`5`) is reached, `201 { session_id, resumed: false }`, `200 { session_id, resumed: true }` for in-progress daily, or `409` (`daily_already_completed` / `daily_abandoned`) |
| `GET` | `/healthz` | Public | Returns `200 OK` if PostgreSQL and Redis pings succeed (`503` otherwise) |

### Static & SPA Fallback Routing

* Requests under `/api/*` and `/ws` never fall back to `index.html` (unknown API paths return JSON `404`).
* `/games/<slug>/game.js` and `/games/<slug>/theme.css` strictly validate `<slug>` against registered plugins in `game.Registry` (returning `404` for unknown or malformed slugs).

### Standard Error Payloads & Codes

* **REST Error:** `{ "error": { "code": "<snake_case>", "message": "<human readable>" } }`
* **WebSocket Error:** `{ "type": "error", "payload": { "code": "<snake_case>", "message": "<human readable>" } }`
* **Standard Codes:** `unauthorized`, `forbidden`, `not_found`, `invalid_origin`, `invalid_request`, `invalid_credentials`, `auth_busy`, `unsupported_mode`, `invalid_config`, `daily_already_completed`, `daily_abandoned`, `room_not_found`, `room_full`, `kicked_cooldown`, `invalid_room_state`, `player_count_out_of_range`, `cannot_kick_self`, `not_host`, `too_many_rooms`, `too_many_sessions`, `too_many_connections`, `rate_limited`, `actor_overloaded`, `redis_unavailable`, `internal_error`.

### WebSocket Protocol (`GET /ws?room={code}` or `GET /ws?solo={session_id}`)

JSON envelope with strict type routing, monotonic `seq` ordering (subscribe-before-snapshot), and server timestamps for client timer drift compensation. Passing both or neither of `room`/`solo` returns `400 Bad Request` (`invalid_request`). Room codes on `GET /ws?room={code}` are normalized to uppercase. `GET /ws?solo={session_id}` requires that the authenticated user owns `session_id` (`403`/`404` otherwise).

* **Client → Server:**
* `lobby.select_game` (`{ game_slug, config }`): host only; allowed in `lobby` or `postmatch`; validates config via `Plugin.ValidateConfig`
* `lobby.set_ready` (`{ ready: bool }`): active player; allowed in `lobby`
* `lobby.start`: host only; allowed in multiplayer `lobby` or `postmatch` (enforces `MinPlayers <= active_players <= MaxPlayers`, counting `connected` + `reconnecting` seats, returning `player_count_out_of_range` otherwise), and on `mode == 'solo'` sessions in `postmatch` (owner starts a replay match carrying `SeenIDs`; rejected with `invalid_room_state` on `mode == 'daily'`)
* `lobby.return_to_lobby`: host only; allowed in `postmatch` (returns room to `lobby`, keeping players and session scoreboard)
* `lobby.kick` (`{ user_id }`): host only; disallows self-kick; closes target tabs (`4003 kicked`), forfeits immediately if mid-match, and sets `5m` rejoin cooldown
* `lobby.leave`: any user; in `mode == 'multiplayer'`, voluntarily leaves room immediately (triggers host migration and `OnPlayerDisconnect` if mid-match); in `mode == 'daily'`, closes only the client's tab(s) and leaves the run resumable until `SPIEL_ROOM_IDLE_TTL` expires; in `mode == 'solo'`, closes the session and deletes its Redis keys immediately
* `game.action` (`{ type, payload }`): active non-spectating, non-forfeited player while `status == 'playing'`; forwarded verbatim to `Plugin.HandleAction`
* `ping` (`{ client_ts }`): clock-offset sync and sliding TTL keepalive


* **Server → Client:**
* `room.snapshot`: full lobby state, player list (incl. `ready`, `join_seq`, `status`), session scoreboard, active game slug, `seq`
* `game.state`: personalized `ViewForPlayer` projection + `server_now_ms` + `seq`
* `game.event`: transient feedback cue (`invalid_word`, `invalid_answer`, `rate_limited`, `collision`, `bomb_exploded`, `streak_up`, etc.), filtered by `TargetUserID` before fan-out
* `match.finished`: final rankings (`MatchResult`), session scoreboard delta, `updated_personal_streak` (delivered via a single shared `seq` Pub/Sub envelope carrying an internal `personal_streaks` map that is stripped before client delivery; WebSocket fan-out injects `updated_personal_streak` solely into each matching authenticated player's frame and omits it for spectators), `seq`
* `pong` (`{ client_ts, server_now_ms }`): response to `ping`
* `error` (`{ code, message }`)



---

## 10. UI / UX & Visual Aesthetic Direction

Embedded directly into the binary (`go:embed`, semantic HTML5, modern CSS custom properties, vanilla ES modules, zero bundler, fast cold load on mobile networks).

* **DOM / XSS Safety (Mandatory):** The frontend must **never** pass untrusted or dynamic strings (including `display_name`, room codes, Word Bomb live keystrokes, Krillion echoed input, error messages, or dataset text) to `innerHTML`, `outerHTML`, `insertAdjacentHTML`, or `document.write`. All dynamic rendering must use `textContent`, `document.createElement`, and safe DOM attribute APIs.
* **Audio:** `ctx.audioCue(name)` uses lightweight Web Audio API synthesis (zero external audio asset fetches) with a persistent user-accessible mute toggle.

### 10.1 Responsive Ergonomics (Mobile-First + Desktop-Optimized)

* **Mobile (`< 768px`):**
* Built around `100dvh` (`svh`/`dvh`) so mobile browser chrome and soft keyboards never obscure timers, prompts, or submit buttons.
* Thumb-zone primary actions (`>= 44px` tap targets), compact top status bars, and bottom-sheet drawers for room settings and session scoreboards.
* **Wordle** uses a bespoke built-in touch keyboard (suppressing the OS keyboard to preserve vertical screen space); **Krillion** and **Word Bomb** use autofocused native inputs with instant Enter/Go submission.


* **Desktop (`>= 768px` / `>= 1200px`):**
* Centered editorial play stage paired with a clean live-opponent sidebar (miniature Wordle grids, live depth meters in Krillion, radial player ring around the bomb in Word Bomb, live pick indicators in Higher/Lower).
* Full keyboard-first ergonomics (`Enter`, `Esc`, arrow keys for Higher/Lower, direct typing for Wordle/Krillion/Word Bomb).



### 10.2 Platform Hub & Per-Game Bespoke Themes

Rather than forcing every game into one flat dashboard skin, Spiel uses a **refined dark editorial hub** (`Obsidian Ink` canvas `#0B0D12`, crisp hairline borders, subtle grain/ambient glow, `tabular-nums` typography) and dynamically swaps into a **distinct, tactile theme** per game (`data-game="<slug>"`):

| Surface / Game | Visual Identity & Signature Craft |
| --- | --- |
| **Spiel Hub & Lobby** | Warm obsidian gallery, tactile game cards with subtle ambient hover gradients, 4-letter monospace room code badge with one-tap copy, sleek live player chips with color rings. |
| **Krillion** *(Abyssal Descent)* | Inspired by deep-sea atmospheric craft: layered pelagic ocean background that smoothly shifts deeper as your dive score climbs (`#0D3B56` sunlit reef → `#061829` twilight zone → `#03070F` abyssal trench), luminous animated sonar countdown ring, vertical live **Depth Gauge** (`0 m → 7,000 m`), bioluminescent tier badges (`Plankton` muted teal → `One in a Krillion` radiant gold/cyan shimmer). |
| **Wordle** *(Ink & Press)* | Editorial print-studio minimalism: deep slate or warm linen toggleable board, crisp 3D `rotateX` tile flip reveals with staggered timing, tactile keycap depth, live miniaturized color-tile opponent boards on desktop / swipeable strip on mobile, plus a high-contrast colorblind palette toggle. |
| **Word Bomb** *(Arcade Pyrotechnics)* | Kinetic dark volcanic canvas (`#110F15`), pulsing glowing syllable core wrapped in a smooth SVG countdown fuse ring that shifts amber → crimson with a subtle heartbeat scale below 3 seconds, live keystroke mirror strip, and a glowing 21-letter (configurable to 26) bonus progress ribbon. |
| **Higher / Lower** *(Editorial Split-Stage)* | Bold split-screen duel (top/bottom on mobile, 50/50 side-by-side on desktop) with distinct duotone category cards, centered circular `VS` badge that morphs into a crisp check/cross on reveal, and smooth rolling odometer numerals when the hidden stat unveils. |

* **Motion Respect:** Honors `prefers-reduced-motion` across all game animations and transitions.

---

## 11. Local Development & Standalone Deployment

### Docker Compose (`compose.yml`)

Provides Dockerized PostgreSQL 17 and Redis 7 out of the box (with an optional containerized `spiel` service):

```yaml
services:
  postgres:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: spiel
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:-spiel_dev_password}
      POSTGRES_DB: spiel
    ports:
      - "127.0.0.1:5432:5432"
    volumes:
      - spiel_pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U spiel -d spiel"]
      interval: 5s
      timeout: 3s
      retries: 10

  redis:
    image: redis:7-alpine
    restart: unless-stopped
    command: ["redis-server", "--save", "", "--appendonly", "no", "--maxmemory", "128mb", "--maxmemory-policy", "noeviction"]
    ports:
      - "127.0.0.1:6379:6379"
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

volumes:
  spiel_pgdata:

```

### Build & Run (Standalone Binary, Go 1.23+)

```bash
docker compose up -d postgres redis
CGO_ENABLED=0 go build -o spiel ./cmd/spiel
export SPIEL_DATABASE_URL="postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable"
export SPIEL_REDIS_URL="redis://127.0.0.1:6379/0"
export SPIEL_DAILY_SALT="$(openssl rand -hex 32)"
# Set SPIEL_SECURE_COOKIES=false when testing plain HTTP on a non-localhost origin
./spiel user add --username admin --display-name "Admin" --admin
./spiel serve

```

### Graceful Shutdown

* On `SIGTERM` / `SIGINT`, `spiel serve` stops accepting new HTTP/WS connections, snapshots all active room and solo match states to Redis, closes open WebSockets with `1001 Going Away`, waits briefly for in-flight match-completion DB transactions, and drains the PostgreSQL pool.

### Production Reverse Proxy & Redis Requirements

* Upgrade WebSocket connections on `/ws` (`Upgrade`, `Connection: upgrade`, `proxy_http_version 1.1`).
* Set long read/send timeouts on `/ws` (e.g., `3600s`) paired with server-side WebSocket ping/pong keepalives every `25s`.
* Terminate TLS at the proxy, forward single-IP `X-Real-IP` (or configured `SPIEL_REAL_IP_HEADER`), and keep `SPIEL_SECURE_COOKIES=true` and `SPIEL_TRUST_PROXY=true`.
* Keep Redis bound to a private interface/network with authentication (`--requirepass` or ACLs) enabled in production, and maintain `--maxmemory-policy noeviction` sized appropriately for expected concurrent rooms.

---

## 12. V1 Verification Checklist

* [ ] **Modularity Audit:** Confirm zero imports of `internal/games/*` inside `internal/room`, `internal/ws`, `internal/api`, or `internal/stats`; verify a dummy stub plugin can be added and launched without modifying core logic.
* [ ] **Private Auth & WS Security:** Confirm unauthenticated requests to protected `/api/*` endpoints (excluding public `POST /api/auth/login` and `GET /healthz`) and `/ws` return `401`, cross-origin / missing / `null` Origin WebSocket upgrades return `403`, `GET /ws?solo={session_id}` rejects non-owners (`403`), logout / `passwd` / `delete` terminate open WebSockets immediately, and login rate limiting plus Argon2id dummy hash timing protection engage correctly.
* [ ] **Krillion Zero-Answer-Leak Test:** Inspect every HTTP response, WebSocket frame, DOM node, PostgreSQL `matches` row, and `match_players.stats` JSON during and after solo and multiplayer Krillion runs; verify **zero** valid answer pools, optimal answers, or other players' answer text ever appear anywhere, and verify `/api/stats/me` and `/api/leaderboard/{slug}` never expose `matches.seed`.
* [ ] **Krillion Collision, Anti-Probing & Fuzzy Guard:** Verify two players submitting aliases of the same canonical entity trigger the 50% collision penalty rounded down on points, confirm cooldown/attempt caps throttle brute-force probing, and confirm `Deep Cut` / `One in a Krillion` accept only exact normalized canonical/alias matches while ties resolve deterministically to the lowest tier.
* [ ] **Wordle Exact Evaluation & Spoiler-Free Race:** Verify duplicate-letter edge cases (e.g., guessing `SPEED` against `ABIDE` or `CREEP`) match canonical two-pass rules, and confirm opponent WebSocket payloads never contain guessed letters.
* [ ] **Word Bomb Determinism & Fairness:** Verify used words cannot be replayed, fragments always have available dictionary candidates, fuse timeouts deduct a life cleanly, and clearing the letter tracker awards `+1` life up to max.
* [ ] **Higher/Lower Tie & Modes:** Verify exact numeric ties count as correct, Showdown scores speed + accuracy across 10 rounds, and Elimination handles simultaneous final-round misses gracefully.
* [ ] **Reconnect & Host Migration:** Drop a player's connection mid-match, reconnect within 60s, and verify full state restoration; drop the host past 60s and verify clean host promotion.
* [ ] **Mobile & Desktop Ergonomics:** Verify all four games play cleanly on a 375x667 mobile viewport with soft keyboard open (no clipped prompts/timers) and scale cleanly on 1440p desktop viewports.

---