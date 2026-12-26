# Spiel: Architecture Document

**Stage:** `architecture`
**Source of Truth:** [spec.md](file:///home/sp/battlestation/spiel/spec.md)
**Target Runtime:** Single Go binary (Go 1.26+), embedded static UI and datasets via `go:embed`, PostgreSQL 17, Redis 7, zero Node/bundler dependency.

---

## 1. Architectural Principles & Hard Invariants

Spiel separates a game-agnostic real-time platform core from isolated backend and frontend game plugins.

| Invariant | Enforcement Mechanism |
| --- | --- |
| Server-authoritative state | Clients send intent only (`game.action`, `lobby.*`). All PRNG seeds, timers, scoring, and secrets live inside server `game.State` and Redis metadata. |
| Zero secret leakage & Krillion non-disclosure | Every state broadcast passes through `Plugin.ViewForPlayer(state, viewerID)`. Krillion never includes answer pools, valid answers, top-tier answers, or other players' submitted text in any view, event, DB column, log, or API response. `matches.seed` and `current_match_seed` are never returned by HTTP or WebSocket endpoints. |
| Single-writer room concurrency | Each active room or solo session runs one dedicated goroutine (`room.Actor`). Client intents enter bounded `actionCh` (capacity `256`, non-blocking drop with `actor_overloaded`). Ticks, disconnects, leaves, revocations, and shutdown enter an unbounded FIFO control queue with wake channel so control signals are never dropped. |
| Strict plugin isolation | `internal/game`, `internal/room`, `internal/ws`, `internal/api`, and `internal/stats` must never import any package under `internal/games/*` or branch on game slug literals. Enforcement is verified automatically by an AST import audit test in `tests/unit/arch/imports_test.go`. |
| Bounded shared memory | Static datasets and precomputed substring indexes are loaded once at startup into immutable structs and passed read-only to plugins. Rooms never copy dictionaries. |
| Snapshot determinism | Per-match PRNG state derived from `ctx.Seed` is stored inside each plugin's `State` struct and serialized by `MarshalState` / `UnmarshalState`. |
| Subscribe-before-snapshot ordering | WebSocket handlers subscribe to the Redis Pub/Sub channel before reading actor snapshot state, buffering envelopes and flushing only `ephemeral == true || seq > snapshot_seq`. |

### Go Module & Dependencies

* **Module path:** `module spiel`
* **Go version:** `go 1.23`
* **Build target:** `CGO_ENABLED=0 go build -o spiel ./cmd/spiel`
* **Approved external dependencies** (all pure Go, compatible with `CGO_ENABLED=0`):
  * `github.com/google/uuid` - UUID generation and parsing
  * `github.com/jackc/pgx/v5` - PostgreSQL driver and `pgxpool` connection pooling
  * `github.com/redis/go-redis/v9` - Redis 7 commands and Pub/Sub
  * `github.com/coder/websocket` - RFC 6455 WebSocket server/client with context support
  * `golang.org/x/crypto` - Argon2id password hashing
  * `golang.org/x/term` - TTY detection and no-echo password prompts
  * `golang.org/x/text` - Unicode NFKC/NFD normalization for Krillion matching
* **Standard library primitives:** `net/http` (Go 1.22+ method and pattern mux), `log/slog`, `embed`, `crypto/rand`, `crypto/sha256`, `crypto/hmac`, `crypto/subtle`, `net/netip`, `encoding/json`, `math/rand/v2`, `testing`, `net/http/httptest`.
* **Production UI:** Vanilla ES modules and CSS custom properties served via `go:embed`; zero Node runtime or bundler required.

---

## 2. Repository Layout & Explicit File Paths

```text
spiel/
├── go.mod
├── go.sum
├── compose.yml
├── spec.md
├── architecture.md
├── cmd/
│   └── spiel/
│       └── main.go
├── internal/
│   ├── apperr/
│   │   └── errors.go
│   ├── config/
│   │   └── config.go
│   ├── db/
│   │   ├── postgres.go
│   │   ├── migrate.go
│   │   └── migrations/
│   │       └── 001_init.sql
│   ├── redisstore/
│   │   ├── client.go
│   │   ├── keys.go
│   │   ├── room_store.go
│   │   ├── solo_store.go
│   │   └── pubsub.go
│   ├── auth/
│   │   ├── avatar.go
│   │   ├── password.go
│   │   ├── ratelimit.go
│   │   ├── revocation.go
│   │   ├── service.go
│   │   └── session.go
│   ├── cli/
│   │   ├── cli.go
│   │   ├── serve.go
│   │   └── user.go
│   ├── game/
│   │   ├── config_schema.go
│   │   ├── plugin.go
│   │   ├── registry.go
│   │   ├── seed.go
│   │   └── types.go
│   ├── dataset/
│   │   ├── loader.go
│   │   ├── wordle.go
│   │   ├── krillion.go
│   │   ├── wordbomb.go
│   │   └── higherlower.go
│   ├── games/
│   │   ├── register.go
│   │   ├── wordle/
│   │   │   ├── config.go
│   │   │   ├── eval.go
│   │   │   ├── plugin.go
│   │   │   ├── state.go
│   │   │   └── view.go
│   │   ├── krillion/
│   │   │   ├── config.go
│   │   │   ├── matcher.go
│   │   │   ├── normalize.go
│   │   │   ├── plugin.go
│   │   │   ├── state.go
│   │   │   └── view.go
│   │   ├── wordbomb/
│   │   │   ├── config.go
│   │   │   ├── index.go
│   │   │   ├── plugin.go
│   │   │   ├── state.go
│   │   │   └── view.go
│   │   └── higherlower/
│   │       ├── config.go
│   │       ├── plugin.go
│   │       ├── state.go
│   │       └── view.go
│   ├── stats/
│   │   ├── service.go
│   │   └── store.go
│   ├── room/
│   │   ├── actor.go
│   │   ├── code.go
│   │   ├── manager.go
│   │   ├── recovery.go
│   │   ├── scoreboard.go
│   │   ├── solo.go
│   │   └── types.go
│   ├── ws/
│   │   ├── client.go
│   │   ├── handler.go
│   │   ├── hub.go
│   │   ├── origin.go
│   │   └── protocol.go
│   └── api/
│       ├── auth_handlers.go
│       ├── games_handlers.go
│       ├── health_handlers.go
│       ├── middleware.go
│       ├── response.go
│       ├── room_handlers.go
│       ├── server.go
│       ├── solo_handlers.go
│       ├── static_handlers.go
│       └── stats_handlers.go
├── data/
│   ├── embed.go
│   ├── wordle/
│   │   ├── answers.txt
│   │   └── guesses.txt
│   ├── krillion/
│   │   └── core.json
│   ├── wordbomb/
│   │   └── words.txt
│   └── higherlower/
│       ├── countries.json
│       ├── world_cities.json
│       ├── peaks.json
│       ├── cinema.json
│       └── science_space.json
├── web/
│   ├── embed.go
│   ├── index.html
│   ├── favicon.svg
│   ├── css/
│   │   ├── tokens.css
│   │   ├── base.css
│   │   ├── hub.css
│   │   └── lobby.css
│   ├── js/
│   │   ├── main.js
│   │   ├── api.js
│   │   ├── ws.js
│   │   ├── router.js
│   │   ├── store.js
│   │   ├── audio.js
│   │   ├── dom.js
│   │   ├── game_host.js
│   │   └── components/
│   │       ├── config_form.js
│   │       ├── hub.js
│   │       ├── leaderboard.js
│   │       ├── lobby.js
│   │       ├── login.js
│   │       ├── scoreboard.js
│   │       ├── stats.js
│   │       └── toast.js
│   └── games/
│       ├── wordle/
│       │   ├── game.js
│       │   └── theme.css
│       ├── krillion/
│       │   ├── game.js
│       │   └── theme.css
│       ├── wordbomb/
│       │   ├── game.js
│       │   └── theme.css
│       └── higherlower/
│           ├── game.js
│           └── theme.css
└── tests/
    ├── testutil/
    │   ├── clock.go
    │   ├── dummyplugin.go
    │   ├── env.go
    │   ├── fixtures.go
    │   ├── pg.go
    │   ├── redis.go
    │   └── ws.go
    ├── testdata/
    │   ├── wordle/
    │   │   ├── answers.txt
    │   │   └── guesses.txt
    │   ├── krillion/
    │   │   └── pack.json
    │   ├── wordbomb/
    │   │   └── words.txt
    │   ├── higherlower/
    │   │   └── deck.json
    │   └── invalid/
    │       ├── krillion_dup_norm.json
    │       ├── krillion_bad_tier.json
    │       ├── higherlower_few_items.json
    │       └── wordle_short.txt
    ├── unit/
    │   ├── m0_smoke_test.go
    │   ├── arch/
    │   │   └── imports_test.go
    │   ├── web/
    │   │   └── security_test.go
    │   ├── config/
    │   │   └── config_test.go
    │   ├── auth/
    │   │   ├── password_test.go
    │   │   ├── ratelimit_test.go
    │   │   └── avatar_test.go
    │   ├── dataset/
    │   │   └── loader_test.go
    │   ├── games/
    │   │   ├── wordle/
    │   │   │   ├── eval_test.go
    │   │   │   └── plugin_test.go
    │   │   ├── krillion/
    │   │   │   ├── normalize_test.go
    │   │   │   ├── matcher_test.go
    │   │   │   └── plugin_test.go
    │   │   ├── wordbomb/
    │   │   │   ├── index_test.go
    │   │   │   └── plugin_test.go
    │   │   └── higherlower/
    │   │       └── plugin_test.go
    │   ├── room/
    │   │   ├── code_test.go
    │   │   └── scoreboard_test.go
    │   ├── ws/
    │   │   └── origin_test.go
    │   └── api/
    │       └── middleware_test.go
    ├── integration/
    │   ├── db/
    │   │   └── migrate_test.go
    │   ├── redis/
    │   │   └── store_test.go
    │   ├── auth/
    │   │   └── revocation_test.go
    │   ├── stats/
    │   │   └── persistence_test.go
    │   └── room/
    │       ├── lifecycle_test.go
    │       └── recovery_test.go
    └── e2e/
        ├── api/
        │   └── security_test.go
        ├── games/
        │   ├── krillion_zero_leak_test.go
        │   ├── wordle_race_test.go
        │   ├── wordbomb_match_test.go
        │   └── higherlower_match_test.go
        ├── cli/
        │   └── cli_test.go
        └── ui/
            └── README.md
```

---

## 3. Package Dependency Graph & Isolation Rules

```mermaid
flowchart TD
    CMD["cmd/spiel"] --> CLI["internal/cli"]
    CLI --> CFG["internal/config"]
    CLI --> DB["internal/db"]
    CLI --> REDIS["internal/redisstore"]
    CLI --> AUTH["internal/auth"]
    CLI --> DS["internal/dataset"]
    CLI --> GAMES["internal/games (register.go)"]
    CLI --> GAME["internal/game"]
    CLI --> STATS["internal/stats"]
    CLI --> ROOM["internal/room"]
    CLI --> WS["internal/ws"]
    CLI --> API["internal/api"]
    CLI --> WEB["web (embed)"]
    CLI --> DATA["data (embed)"]

    API --> AUTH
    API --> STATS
    API --> ROOM
    API --> WS
    API --> GAME
    API --> CFG
    API --> APPERR["internal/apperr"]

    WS --> AUTH
    WS --> ROOM
    WS --> REDIS
    WS --> CFG
    WS --> APPERR

    ROOM --> GAME
    ROOM --> REDIS
    ROOM --> STATS
    ROOM --> CFG
    ROOM --> APPERR

    STATS --> DB
    STATS --> GAME
    STATS --> APPERR

    AUTH --> DB
    AUTH --> REDIS
    AUTH --> CFG
    AUTH --> APPERR

    GAMES --> GAME
    GAMES --> DS
    DS --> APPERR
    REDIS --> CFG
    REDIS --> APPERR
    DB --> CFG
    DB --> APPERR
```

**Forbidden Imports (enforced by `tests/unit/arch/imports_test.go`):**

1. `internal/game`, `internal/room`, `internal/ws`, `internal/api`, `internal/stats`, `internal/auth`, `internal/db`, and `internal/redisstore` must not import `internal/games` or any `internal/games/<slug>` package.
2. `internal/games/<slug>` must not import `internal/api`, `internal/ws`, `internal/room`, `internal/stats`, `internal/auth`, `internal/db`, `internal/redisstore`, or any sibling `internal/games/<other>`.
3. Only `internal/cli/serve.go` (and test harnesses) may import `internal/games` to call `games.RegisterAll`.
4. `internal/room`, `internal/ws`, `internal/api`, and `internal/stats` must not contain string literals referencing concrete launch game slugs (`"wordle"`, `"krillion"`, `"wordbomb"`, `"higherlower"`).

---

## 4. Shared Error Codes & Configuration

### 4.1 `internal/apperr/errors.go`

Centralizes every REST and WebSocket error code defined in `spec.md` Section 9.

```go
package apperr

type Code string

const (
    CodeUnauthorized           Code = "unauthorized"
    CodeForbidden              Code = "forbidden"
    CodeNotFound               Code = "not_found"
    CodeInvalidOrigin          Code = "invalid_origin"
    CodeInvalidRequest         Code = "invalid_request"
    CodeInvalidCredentials     Code = "invalid_credentials"
    CodeAuthBusy               Code = "auth_busy"
    CodeUnsupportedMode        Code = "unsupported_mode"
    CodeInvalidConfig          Code = "invalid_config"
    CodeDailyAlreadyCompleted  Code = "daily_already_completed"
    CodeDailyAbandoned         Code = "daily_abandoned"
    CodeRoomNotFound           Code = "room_not_found"
    CodeRoomFull               Code = "room_full"
    CodeKickedCooldown         Code = "kicked_cooldown"
    CodeInvalidRoomState       Code = "invalid_room_state"
    CodePlayerCountOutOfRange  Code = "player_count_out_of_range"
    CodeCannotKickSelf         Code = "cannot_kick_self"
    CodeNotHost                Code = "not_host"
    CodeTooManyRooms           Code = "too_many_rooms"
    CodeTooManySessions        Code = "too_many_sessions"
    CodeTooManyConnections     Code = "too_many_connections"
    CodeRateLimited            Code = "rate_limited"
    CodeActorOverloaded        Code = "actor_overloaded"
    CodeRedisUnavailable       Code = "redis_unavailable"
    CodeInternalError          Code = "internal_error"
)

type Error struct {
    Code       Code   `json:"code"`
    Message    string `json:"message"`
    HTTPStatus int    `json:"-"`
    RetryAfter int    `json:"-"` // Optional seconds for Retry-After header
    Err        error  `json:"-"`
}

func (e *Error) Error() string
func (e *Error) Unwrap() error

func New(code Code, message string) *Error
func Wrap(code Code, message string, err error) *Error
func WithRetryAfter(err *Error, seconds int) *Error
func As(err error) (*Error, bool)
func HTTPStatusFor(code Code) int
```

**Default HTTP status mapping:** `400` (`invalid_request`, `unsupported_mode`, `invalid_config`, `invalid_room_state`, `player_count_out_of_range`, `cannot_kick_self`), `401` (`unauthorized`, `invalid_credentials`), `403` (`forbidden`, `invalid_origin`, `kicked_cooldown`, `not_host`), `404` (`not_found`, `room_not_found`), `409` (`daily_already_completed`, `daily_abandoned`, `room_full`), `429` (`rate_limited`, `too_many_rooms`, `too_many_sessions`, `too_many_connections`), `503` (`auth_busy`, `redis_unavailable`, `actor_overloaded`), `500` (`internal_error`).

### 4.2 `internal/config/config.go`

Reads environment variables directly (no `.env` auto-loading).

```go
package config

import (
    "log/slog"
    "net/http"
    "net/netip"
    "net/url"
    "time"
)

type Config struct {
    Addr           string        // SPIEL_ADDR, default ":8080"
    BaseURLRaw     string        // SPIEL_BASE_URL, default "http://localhost:8080"
    BaseURL        *url.URL      // Parsed canonical origin (scheme + host[:port], no path/query/fragment)
    WSOrigin       string        // Derived ws:// or wss:// origin matching BaseURL
    DatabaseURL    string        // SPIEL_DATABASE_URL (required)
    RedisURL       string        // SPIEL_REDIS_URL (required for serve; optional for user CLI)
    DailySalt      string        // SPIEL_DAILY_SALT (required for serve, >= 32 UTF-8 bytes)
    DataDir        string        // SPIEL_DATA_DIR (empty means embedded datasets)
    DBMaxConns     int32         // SPIEL_DB_MAX_CONNS, default 10, range [2, 25]
    SessionTTL     time.Duration // SPIEL_SESSION_TTL, default 720h, > 0
    RoomIdleTTL    time.Duration // SPIEL_ROOM_IDLE_TTL, default 2h, > 0
    ReconnectGrace time.Duration // SPIEL_RECONNECT_GRACE, default 60s, > 0
    SecureCookies  bool          // SPIEL_SECURE_COOKIES, default true
    TrustProxy     bool          // SPIEL_TRUST_PROXY, default false
    RealIPHeader   string        // SPIEL_REAL_IP_HEADER, default "X-Real-IP"
}

func LoadServeConfig(getenv func(string) string, logger *slog.Logger) (*Config, error)
func LoadUserCLIConfig(getenv func(string) string) (*Config, error)
func (c *Config) ValidateServe(logger *slog.Logger) error
func (c *Config) ExtractClientIP(r *http.Request, logger *slog.Logger) netip.Addr
func EffectivePort(u *url.URL) string // "80" for http, "443" for https, else explicit port
```

**Validation rules:**
* `BaseURL` must parse with scheme `http` or `https`, non-empty hostname, empty path (or `/`, normalized to empty), empty query, empty fragment, and no userinfo.
* `DailySalt` must have `len([]byte(c.DailySalt)) >= 32` for `serve`.
* `DBMaxConns` in `[2, 25]`.
* `SessionTTL`, `RoomIdleTTL`, `ReconnectGrace` strictly `> 0`.
* Log a `WARN` if `BaseURL.Scheme == "https" && !SecureCookies`.
* `ExtractClientIP`: when `TrustProxy == true`, trim the single header value of `RealIPHeader` and validate with `netip.ParseAddr`; multi-value (e.g., comma-separated) or malformed values log a `WARN` and fall back to socket `r.RemoteAddr`.

---

## 5. PostgreSQL Layer & Schema (`internal/db/`)

### 5.1 `internal/db/migrations/001_init.sql`

```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS users (
    id            UUID PRIMARY KEY,
    username      TEXT UNIQUE NOT NULL CHECK (username ~ '^[a-z0-9._-]{2,32}$'),
    display_name  TEXT NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 64),
    avatar_color  TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS matches (
    id          UUID PRIMARY KEY,
    game_slug   TEXT NOT NULL,
    mode        TEXT NOT NULL CHECK (mode IN ('solo', 'daily', 'multiplayer')),
    status      TEXT NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress', 'finished', 'abandoned')),
    room_code   TEXT NULL,
    seed        BIGINT NOT NULL,
    config      JSONB NOT NULL,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_matches_game_started ON matches(game_slug, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_matches_room_code ON matches(room_code);

CREATE TABLE IF NOT EXISTS match_players (
    match_id UUID NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    user_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rank     INT NOT NULL,
    score    INT NOT NULL,
    won      BOOLEAN NOT NULL,
    stats    JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (match_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_match_players_user_id ON match_players(user_id);

CREATE TABLE IF NOT EXISTS user_game_stats (
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    game_slug         TEXT NOT NULL,
    games_played      INT NOT NULL DEFAULT 0,
    wins              INT NOT NULL DEFAULT 0,
    current_streak    INT NOT NULL DEFAULT 0,
    best_streak       INT NOT NULL DEFAULT 0,
    best_score        INT NOT NULL DEFAULT 0,
    daily_streak      INT NOT NULL DEFAULT 0,
    best_daily_streak INT NOT NULL DEFAULT 0,
    last_daily_date   DATE NULL,
    extra             JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (user_id, game_slug)
);

CREATE TABLE IF NOT EXISTS daily_completions (
    user_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    game_slug TEXT NOT NULL,
    play_date DATE NOT NULL,
    match_id  UUID NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    score     INT NULL,
    status    TEXT NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress', 'finished', 'abandoned')),
    PRIMARY KEY (user_id, game_slug, play_date)
);
```

### 5.2 `internal/db/postgres.go` & `internal/db/migrate.go`

```go
package db

import (
    "context"
    "embed"
    "github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func Open(ctx context.Context, databaseURL string, maxConns int32) (*pgxpool.Pool, error)
func Migrate(ctx context.Context, pool *pgxpool.Pool) error
```

`Migrate` ensures `schema_migrations` exists, acquires a PostgreSQL transaction-level advisory lock (`pg_advisory_xact_lock`), reads embedded `migrations/*.sql` sorted lexicographically, executes each unapplied migration once inside a transaction, and records its version.

---

## 6. Redis Store & Pub/Sub (`internal/redisstore/`)

All Redis keys live under `spiel:` with sliding TTL equal to `SPIEL_ROOM_IDLE_TTL`. Redis runs with `--maxmemory-policy noeviction`.

### 6.1 `internal/redisstore/keys.go`

```go
package redisstore

const (
    ChannelAuthRevocations = "spiel:auth:revocations"
    RoomScanPattern        = "spiel:room:????"
    SoloScanPattern        = "spiel:solo:*"
)

func RoomMetaKey(code string) string       // "spiel:room:{code}"
func RoomPlayersKey(code string) string    // "spiel:room:{code}:players"
func RoomKicksKey(code string) string      // "spiel:room:{code}:kicks"
func RoomMatchKey(code string) string      // "spiel:room:{code}:match"
func RoomEventsChannel(code string) string // "spiel:room:{code}:events"

func SoloMetaKey(sessionID string) string       // "spiel:solo:{session_id}"
func SoloMatchKey(sessionID string) string      // "spiel:solo:{session_id}:match"
func SoloEventsChannel(sessionID string) string // "spiel:solo:{session_id}:events"
```

### 6.2 `internal/redisstore/client.go`

```go
package redisstore

import (
    "context"
    "time"
    "github.com/redis/go-redis/v9"
)

type Client struct {
    rdb *redis.Client
}

func Open(ctx context.Context, redisURL string) (*Client, error)
func (c *Client) Raw() *redis.Client
func (c *Client) Ping(ctx context.Context) error
func (c *Client) Close() error
func IsNotFound(err error) bool
func WrapUnavailable(err error) error // Wraps connectivity/OOM errors with apperr.CodeRedisUnavailable
```

### 6.3 `internal/redisstore/room_store.go`

```go
package redisstore

type RoomStatus string

const (
    RoomStatusLobby     RoomStatus = "lobby"
    RoomStatusPlaying   RoomStatus = "playing"
    RoomStatusPostMatch RoomStatus = "postmatch"
)

type SeatStatus string

const (
    SeatConnected    SeatStatus = "connected"
    SeatReconnecting SeatStatus = "reconnecting"
    SeatSpectating   SeatStatus = "spectating"
    SeatForfeited    SeatStatus = "forfeited"
)

type RoomRecord struct {
    Code                  string                `json:"code"`
    HostID                uuid.UUID             `json:"host_id"`
    Status                RoomStatus            `json:"status"`
    SelectedGame          string                `json:"selected_game"`
    GameConfig            json.RawMessage       `json:"game_config"`
    CurrentMatchID        *uuid.UUID            `json:"current_match_id,omitempty"`
    CurrentMatchSeed      int64                 `json:"current_match_seed,omitempty"`
    CurrentMatchStartedAt *time.Time            `json:"current_match_started_at,omitempty"`
    SessionScores         map[uuid.UUID]int     `json:"session_scores"`
    NextJoinSeq           uint64                `json:"next_join_seq"`
    Seq                   uint64                `json:"seq"`
    CreatedAt             time.Time             `json:"created_at"`
}

type PlayerSeat struct {
    UserID         uuid.UUID  `json:"user_id"`
    Status         SeatStatus `json:"status"`
    Ready          bool       `json:"ready"`
    JoinSeq        uint64     `json:"join_seq"`
    DisconnectedAt *time.Time `json:"disconnected_at,omitempty"`
    TabCount       int        `json:"tab_count"`
}

type RoomStore struct {
    client *Client
    ttl    time.Duration
}

func NewRoomStore(client *Client, ttl time.Duration) *RoomStore
func (s *RoomStore) TryCreateRoom(ctx context.Context, rec RoomRecord) (bool, error) // SET NX with TTL
func (s *RoomStore) LoadRoom(ctx context.Context, code string) (*RoomRecord, error)
func (s *RoomStore) LoadPlayers(ctx context.Context, code string) (map[uuid.UUID]PlayerSeat, error)
func (s *RoomStore) LoadKicks(ctx context.Context, code string) (map[uuid.UUID]time.Time, error)
func (s *RoomStore) LoadMatchState(ctx context.Context, code string) ([]byte, error)
func (s *RoomStore) SaveCheckpoint(ctx context.Context, rec RoomRecord, players map[uuid.UUID]PlayerSeat, matchBytes []byte) error
func (s *RoomStore) SetKick(ctx context.Context, code string, userID uuid.UUID, expiresAt time.Time) error
func (s *RoomStore) DeleteKick(ctx context.Context, code string, userID uuid.UUID) error
func (s *RoomStore) RefreshTTL(ctx context.Context, code string) error
func (s *RoomStore) DeleteRoom(ctx context.Context, code string) error
func (s *RoomStore) ScanRoomCodes(ctx context.Context) ([]string, error) // Uses SCAN, never KEYS
```

### 6.4 `internal/redisstore/solo_store.go`

```go
package redisstore

type SoloRecord struct {
    SessionID             uuid.UUID       `json:"session_id"`
    UserID                uuid.UUID       `json:"user_id"`
    GameSlug              string          `json:"game_slug"`
    Mode                  string          `json:"mode"` // "solo" | "daily"
    PlayDate              string          `json:"play_date,omitempty"` // YYYY-MM-DD UTC for daily
    Status                RoomStatus      `json:"status"`
    Config                json.RawMessage `json:"config"`
    CurrentMatchID        *uuid.UUID      `json:"current_match_id,omitempty"`
    CurrentMatchSeed      int64           `json:"current_match_seed,omitempty"`
    CurrentMatchStartedAt *time.Time      `json:"current_match_started_at,omitempty"`
    SeenIDs               []string        `json:"seen_ids,omitempty"`
    Seq                   uint64          `json:"seq"`
    CreatedAt             time.Time       `json:"created_at"`
    UpdatedAt             time.Time       `json:"updated_at"`
}

type SoloStore struct {
    client *Client
    ttl    time.Duration
}

func NewSoloStore(client *Client, ttl time.Duration) *SoloStore
func (s *SoloStore) Create(ctx context.Context, rec SoloRecord, matchBytes []byte) error
func (s *SoloStore) Load(ctx context.Context, sessionID uuid.UUID) (*SoloRecord, error)
func (s *SoloStore) LoadMatchState(ctx context.Context, sessionID uuid.UUID) ([]byte, error)
func (s *SoloStore) SaveCheckpoint(ctx context.Context, rec SoloRecord, matchBytes []byte) error
func (s *SoloStore) ExistsBoth(ctx context.Context, sessionID uuid.UUID) (bool, error) // Returns (false, err) on Redis error vs (false, nil) on missing key
func (s *SoloStore) RefreshTTL(ctx context.Context, sessionID uuid.UUID) error
func (s *SoloStore) Delete(ctx context.Context, sessionID uuid.UUID) error
func (s *SoloStore) ScanSessionIDs(ctx context.Context) ([]uuid.UUID, error) // Uses SCAN, filters meta keys only
```

### 6.5 `internal/redisstore/pubsub.go`

```go
package redisstore

type Envelope struct {
    Seq             uint64             `json:"seq"`
    Ephemeral       bool               `json:"ephemeral,omitempty"`
    TargetUserID    *uuid.UUID         `json:"target_user_id,omitempty"`
    PersonalStreaks map[uuid.UUID]int  `json:"personal_streaks,omitempty"` // Stripped before WS delivery
    Message         json.RawMessage    `json:"message"`
}

type RevocationReason string

const (
    RevocationPasswd RevocationReason = "passwd"
    RevocationDelete RevocationReason = "delete"
)

type RevocationEvent struct {
    UserID uuid.UUID        `json:"user_id"`
    Reason RevocationReason `json:"reason"`
}

type PubSub struct {
    client *Client
}

func NewPubSub(client *Client) *PubSub
func (p *PubSub) PublishEnvelope(ctx context.Context, channel string, env Envelope) error
func (p *PubSub) PublishRevocation(ctx context.Context, evt RevocationEvent) error
func (p *PubSub) Subscribe(ctx context.Context, channel string) (<-chan []byte, func() error, error)
```

---

## 7. Authentication, Authorization & CLI (`internal/auth/`, `internal/cli/`)

### 7.1 `internal/auth/`

```go
// avatar.go
package auth
func AvatarColorForUsername(username string) string // Deterministic pick from accessible palette

// password.go
const (
    ArgonMemoryKiB   uint32 = 32 * 1024
    ArgonIterations  uint32 = 3
    ArgonParallelism uint8  = 1
    ArgonSaltLen     int    = 16
    ArgonKeyLen      int    = 32
    MinPasswordBytes int    = 8
    MaxPasswordBytes int    = 128
    ArgonMaxConc     int    = 2
    ArgonAcquireWait        = 250 * time.Millisecond
)

type PasswordHasher struct {
    sem       chan struct{}
    dummyHash string
}

func NewPasswordHasher() (*PasswordHasher, error)
func ValidatePasswordLength(password string) error
func (h *PasswordHasher) Hash(ctx context.Context, password string) (string, error)
func (h *PasswordHasher) Verify(ctx context.Context, password, encodedHash string) (bool, error)
func (h *PasswordHasher) VerifyDummy(ctx context.Context, password string) error // Constant-time unknown-user defense

// session.go
const SessionCookieName = "spiel_session"

type User struct {
    ID          uuid.UUID `json:"id"`
    Username    string    `json:"username"`
    DisplayName string    `json:"display_name"`
    AvatarColor string    `json:"avatar_color"`
    Role        string    `json:"role"`
    CreatedAt   time.Time `json:"created_at,omitempty"`
}

type Session struct {
    TokenHash []byte
    User      User
    ExpiresAt time.Time
}

func GenerateSessionToken() (raw string, tokenHash []byte, err error) // 32 crypto/rand bytes, base64url, SHA-256 hash
func HashSessionToken(raw string) ([]byte, error)

// ratelimit.go
type IPRateLimiter struct { /* mutex + map[netip.Addr]*bucket + LRU doubly-linked list */ }

func NewIPRateLimiter(ratePerMin float64, burst int, maxEntries int, idleTTL time.Duration) *IPRateLimiter
func (l *IPRateLimiter) Allow(ip netip.Addr, now time.Time) (allowed bool, retryAfter time.Duration)
// Defaults in serve: ratePerMin=5, burst=10, maxEntries=10000, idleTTL=10m.

// service.go
type Service struct { /* pool, hasher, pubsub (optional for CLI), sessionTTL, secureCookies */ }

func NewService(pool *pgxpool.Pool, hasher *PasswordHasher, pubsub *redisstore.PubSub, sessionTTL time.Duration, secureCookies bool) *Service
func (s *Service) Login(ctx context.Context, username, password string) (*User, string, time.Time, error)
func (s *Service) Logout(ctx context.Context, rawToken string) (tokenHash []byte, err error)
func (s *Service) ValidateSession(ctx context.Context, rawToken string) (*Session, error)
func (s *Service) ValidateSessionByHash(ctx context.Context, tokenHash []byte) (*Session, error)
func (s *Service) CleanupExpiredSessions(ctx context.Context) (int64, error)
func (s *Service) SetSessionCookie(w http.ResponseWriter, rawToken string, expiresAt time.Time)
func (s *Service) ClearSessionCookie(w http.ResponseWriter)

// CLI account management
func (s *Service) AddUser(ctx context.Context, username, displayName, password string, admin bool) (*User, error)
func (s *Service) SetPassword(ctx context.Context, username, password string) (uuid.UUID, error)
func (s *Service) DeleteUser(ctx context.Context, username string) (uuid.UUID, error)
func (s *Service) ListUsers(ctx context.Context) ([]User, error)

// revocation.go
type RevocationHandler interface {
    DisconnectSession(tokenHash []byte, code websocket.StatusCode, reason string)
    DisconnectUser(userID uuid.UUID, code websocket.StatusCode, reason string)
    HandleUserDeleted(ctx context.Context, userID uuid.UUID)
    ActiveSessions() []SessionRef
}

type SessionRef struct {
    TokenHash []byte
    UserID    uuid.UUID
}

type Revalidator struct { /* auth *Service, pubsub *redisstore.PubSub, handler RevocationHandler, interval 30s */ }

func NewRevalidator(authSvc *Service, pubsub *redisstore.PubSub, handler RevocationHandler) *Revalidator
func (r *Revalidator) Run(ctx context.Context) error
```

**Security notes:**
* `Login` rejects `len([]byte(password)) > 128` immediately with `401 invalid_credentials` without touching Argon2id.
* When `username` is missing, `VerifyDummy` runs Argon2id through the 2-slot semaphore before returning `401 invalid_credentials`.
* Semaphore saturation (`250ms` timeout) returns `503 auth_busy` with `Retry-After: 1`.
* `SetPassword` revokes all sessions in PostgreSQL and publishes `{ user_id, reason: "passwd" }` to `spiel:auth:revocations` if Redis is configured.
* `DeleteUser` deletes the user (cascading in PostgreSQL) and publishes `{ user_id, reason: "delete" }` if Redis is configured.
* `Revalidator` both subscribes to `spiel:auth:revocations` and polls PostgreSQL every `30s` (checking `expires_at > NOW()` and user existence) to close revoked WebSockets (`4001 session_revoked`) and trigger `HandleUserDeleted`.

### 7.2 `internal/cli/` & `cmd/spiel/main.go`

```go
// internal/cli/cli.go
package cli
func Run(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, getenv func(string) string) int

// internal/cli/user.go
// Subcommands:
//   spiel user add --username <name> [--display-name "<label>"] [--admin]
//   spiel user passwd --username <name>
//   spiel user delete --username <name>
//   spiel user list
// Uses term.IsTerminal(int(stdin.Fd())) and term.ReadPassword; fails fast non-zero if stdin is not a TTY.

// internal/cli/serve.go
// Subcommand: spiel serve
// Boot order:
//   1. config.LoadServeConfig + fail-fast validation
//   2. db.Open + db.Migrate
//   3. redisstore.Open + Ping
//   4. dataset.LoadAll(cfg.DataDir, data.FS)
//   5. game.NewRegistry + games.RegisterAll
//   6. auth.NewPasswordHasher + auth.NewService
//   7. stats.NewStore + stats.NewService
//   8. ws.NewHub + room.NewManager + room.Recover
//   9. auth.NewRevalidator (background goroutine)
//  10. api.New + http.Server ListenAndServe
//  11. SIGINT/SIGTERM graceful shutdown: stop accept -> snapshot all actors ->
//      close WS 1001 Going Away -> wait in-flight DB writes -> drain pgxpool & Redis.
```

---

## 8. Game Plugin Contract & Static Datasets

### 8.1 `internal/game/`

```go
// types.go
package game

type Mode string

const (
    ModeSolo        Mode = "solo"
    ModeDaily       Mode = "daily"
    ModeMultiplayer Mode = "multiplayer"
)

type Metadata struct {
    Slug                string `json:"slug"`
    Name                string `json:"name"`
    Tagline             string `json:"tagline"`
    MinPlayers          int    `json:"min_players"`
    MaxPlayers          int    `json:"max_players"`
    SupportsSolo        bool   `json:"supports_solo"`
    SupportsDaily       bool   `json:"supports_daily"`
    SoloHasWinCondition bool   `json:"solo_has_win_condition"`
    ThemeSlug           string `json:"theme_slug"`
}

type ConfigOption struct {
    Value string `json:"value"`
    Label string `json:"label"`
}

type ConfigField struct {
    Key         string         `json:"key"`
    Label       string         `json:"label"`
    Type        string         `json:"type"` // "int" | "bool" | "select"
    Default     any            `json:"default"`
    Min         *int           `json:"min,omitempty"`
    Max         *int           `json:"max,omitempty"`
    Options     []ConfigOption `json:"options,omitempty"`
    Description string         `json:"description,omitempty"`
}

type MatchPlayer struct {
    UserID      uuid.UUID `json:"user_id"`
    DisplayName string    `json:"display_name"`
    AvatarColor string    `json:"avatar_color"`
}

type MatchInitContext struct {
    MatchID uuid.UUID
    Seed    int64
    Mode    Mode
    Players []MatchPlayer
    Config  json.RawMessage
    SeenIDs []string
    Now     time.Time
}

type State any

type Action struct {
    Type    string          `json:"type"`
    Payload json.RawMessage `json:"payload,omitempty"`
}

type RoomEvent struct {
    Type         string          `json:"type"`
    Payload      json.RawMessage `json:"payload,omitempty"`
    TargetUserID *uuid.UUID      `json:"-"` // nil = broadcast to all; non-nil = only that user
}

type Transition struct {
    State          State
    NextTickAt     *time.Time
    Events         []RoomEvent
    SkipCheckpoint bool
    Finished       bool
}

type PlayerResult struct {
    UserID uuid.UUID       `json:"user_id"`
    Rank   int             `json:"rank"`
    Score  int             `json:"score"`
    Won    bool            `json:"won"`
    Stats  json.RawMessage `json:"stats,omitempty"`
}

type MatchResult struct {
    Players         []PlayerResult  `json:"players"`
    HasWinCondition bool            `json:"has_win_condition"`
    Summary         json.RawMessage `json:"summary,omitempty"`
    UsedIDs         []string        `json:"-"` // Server-internal only
}

// plugin.go
type Plugin interface {
    Meta() Metadata
    ConfigSchema() []ConfigField
    ValidateConfig(raw json.RawMessage) (json.RawMessage, error)

    NewMatch(ctx MatchInitContext) (Transition, error)
    HandleAction(state State, playerID uuid.UUID, action Action, now time.Time) (Transition, error)
    OnTick(state State, now time.Time) (Transition, error)
    NextTickAt(state State) *time.Time
    OnPlayerDisconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)
    OnPlayerReconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)

    ViewForPlayer(state State, viewerID uuid.UUID) (json.RawMessage, error)
    MatchResult(state State) (*MatchResult, bool)
    MergeExtraStats(existing json.RawMessage, playerStats json.RawMessage) (json.RawMessage, error)

    MarshalState(state State) ([]byte, error)
    UnmarshalState(data []byte) (State, error)
}

// registry.go
type Registry struct { /* immutable after startup */ }

func NewRegistry() *Registry
func (r *Registry) Register(p Plugin) error // Fails on duplicate or malformed slug
func (r *Registry) Get(slug string) (Plugin, bool)
func (r *Registry) Has(slug string) bool
func (r *Registry) List() []Plugin // Sorted deterministically by slug or registration order
func (r *Registry) Slugs() []string

// seed.go
func RandomSeed() (int64, error)
func DailySeed(salt string, gameSlug string, playDateUTC string) int64
// HMAC-SHA256(key=salt, message=gameSlug+":"+playDateUTC), first 8 bytes big-endian & math.MaxInt64
```

### 8.2 `internal/dataset/` & `data/embed.go`

```go
// data/embed.go
package data
import "embed"
//go:embed wordle/* krillion/* wordbomb/* higherlower/*
var FS embed.FS

// internal/dataset/loader.go
package dataset
type Bundle struct {
    Wordle      *WordleData
    Krillion    *KrillionData
    WordBomb    *WordBombData
    HigherLower *HigherLowerData
}
// When dataDir != "", reads exclusively from os.DirFS(dataDir) and fails fast on missing/invalid files.
// When dataDir == "", reads from embeddedFS.
func LoadAll(dataDir string, embeddedFS fs.FS) (*Bundle, error)
```

* **`internal/dataset/wordle.go`**: `WordleData` (`Answers []string` sorted ascending, `ValidGuesses map[string]struct{}` containing union of answers and guesses). Enforces `^[a-z]{5}$`, deduplication, `>= 365` answers, `len(ValidGuesses) >= len(Answers)`.
* **`internal/dataset/krillion.go`**: `KrillionData` (`Packs []KrillionPack`, `Prompts []KrillionPrompt` sorted by `ID` ascending, `PromptsByID map[string]KrillionPrompt`). Enforces valid tier enum (`plankton`, `too_clever`, `schooler`, `rare`, `deep_cut`, `krillion`), unique `pack_id`, unique prompt `id`, `>= 7` prompts total, `>= 1` entry per prompt, unique `canonical_id` per prompt, non-empty normalized canonical/aliases, and zero duplicate exact normalized strings mapped to different `canonical_id`s within the same prompt.
* **`internal/dataset/wordbomb.go`**: `WordBombData` (`Words []string`, `WordSet map[string]struct{}`). Enforces `^[a-z]{2,}$`, deduplication, `>= 10,000` words.
* **`internal/dataset/higherlower.go`**: `HigherLowerData` (`Decks []Deck`, `DecksByID map[string]Deck`). Enforces `>= 1` deck, unique `deck_id`, `>= 20` items per deck, unique item `id` per deck, non-empty `name`/`metric_label`, finite numeric `value`.

---

## 9. Concrete Game Plugins (`internal/games/`)

### 9.1 `internal/games/register.go`

```go
package games
func RegisterAll(reg *game.Registry, bundle *dataset.Bundle) error
```

Registers `wordle`, `krillion`, `wordbomb`, and `higherlower`. Adding or removing a game is a one-line change here.

### 9.2 Shared Plugin Design Conventions

* Each plugin stores its deterministic PRNG state inside `State` (e.g., `RNGState1, RNGState2 uint64` from `math/rand/v2.PCG` marshaled cleanly in JSON via `MarshalState`/`UnmarshalState`).
* Each plugin stores `Forfeited bool` per player inside `State`. `OnPlayerDisconnect` sets `Forfeited = true` once; `OnPlayerReconnect` leaves `Forfeited` untouched so post-forfeit players view via `ViewForPlayer(state, uuid.Nil)` until match end.
* All ranking uses standard competition ranking (`1, 1, 3` on ties).

### 9.3 Wordle (`internal/games/wordle/`)

* **Files:** `config.go`, `eval.go`, `plugin.go`, `state.go`, `view.go`
* **Constructor:** `func New(ds *dataset.WordleData) *Plugin`
* **Metadata:** `Slug: "wordle"`, `MinPlayers: 2`, `MaxPlayers: 12`, `SupportsSolo: true`, `SupportsDaily: true`, `SoloHasWinCondition: true`, `ThemeSlug: "wordle"`.
* **Config:** `round_seconds` (`int`, default `180`, range `60..600`, `0` = untimed `none`).
* **Actions:** `guess` (`{ "word": string }`). Invalid words emit private `invalid_word` (`TargetUserID = &playerID`) without consuming a guess.
* **Core function (`eval.go`):**
  ```go
  type TileState string // "absent" | "present" | "correct"
  func EvaluateGuess(target, guess string) [5]TileState // Two-pass exact evaluation
  ```
* **View & Reveal Boundary:**
  * Viewer's own board includes guessed letters and tile colors.
  * Opponent boards include **tile colors only** (never letters) plus solved/failed/forfeited flags.
  * `target_word` is omitted while the viewer is still active and guessing, and omitted for spectators (`viewerID == uuid.Nil`, including forfeited players) while the match is in progress. Revealed to solo players when finished, to MP players once they finish, and to all viewers when match ends.
* **Scoring & Tie-break:** `(7 - guesses_used) * 100` when solved (`600..100`), `0` otherwise. Tie-break: solved > unsolved, score desc, `solve_duration_ms` asc, union count of distinct green positions desc, union count of distinct green+yellow positions desc, exact tie.
* **`UsedIDs`:** `[targetWord]` for solo replay avoidance. `MergeExtraStats`: returns `existing` unchanged.

### 9.4 Krillion (`internal/games/krillion/`)

* **Files:** `config.go`, `normalize.go`, `matcher.go`, `plugin.go`, `state.go`, `view.go`
* **Constructor:** `func New(ds *dataset.KrillionData) *Plugin`
* **Metadata:** `Slug: "krillion"`, `MinPlayers: 2`, `MaxPlayers: 12`, `SupportsSolo: true`, `SupportsDaily: true`, `SoloHasWinCondition: true`, `ThemeSlug: "krillion"`.
* **Config:** `preview_seconds` (default `3`, `0..5`), `round_seconds` (default `25`, `15..60`). For `mode == ModeDaily`, `NewMatch` ignores client-supplied config and forces defaults (`3s` / `25s`).
* **Normalization & Matcher:**
  ```go
  // normalize.go
  func Normalize(input string) string
  // NFKC -> NFD strip unicode.Mn -> lowercase -> remove '\'' and '’' ->
  // non-letter/digit to ' ' -> collapse whitespace -> trim ->
  // strip single leading "the ", "a ", or "an " only if remainder is non-empty.

  // matcher.go
  type MatchCandidate struct {
      CanonicalID string
      Tier        dataset.KrillionTier
      Points      int
      Distance    int
  }
  func MatchAnswer(prompt dataset.KrillionPrompt, rawInput string) (MatchCandidate, bool)
  func Levenshtein(a, b []rune) int
  ```
  * Length thresholds measured in runes on the normalized **candidate** canonical/alias string: `< 6` exact only, `6..10` distance `<= 1`, `>= 11` distance `<= 2`.
  * Protected niche tiers (`deep_cut`, `krillion`): exact match only (`distance == 0`).
  * Tie-break: exact over fuzzy -> shortest distance -> lowest tier points -> lexicographically smallest `canonical_id`.
* **Actions:**
  * `submit_answer` (`{ "answer": string }`): rejected during preview with private `invalid_answer` (no attempt consumed, no cooldown started); raw UTF-8 length `> 120` rejected with private `invalid_answer` (no attempt consumed); `< 750ms` since last counted attempt emits private `rate_limited` (no attempt consumed); `>= 8` invalid attempts locks player as `Miss`.
  * `next_round` (Solo only during `reveal` phase): advances immediately instead of waiting for `4s` auto-advance.
* **Collision Penalty & Scoring:** During `reveal`, any `canonical_id` matched by `>= 2` players applies `points = basePoints / 2` (integer floor division on points, `depth_m = points * 10`) and sets `collision: true`.
* **Zero-Answer-Disclosure Guarantee:** `view.go` structs contain **only** prompt text, phase/timers, lock-in booleans during guessing, and (in `reveal`/end) per-player `tier_name`, `points`, `depth_m`, `collision` (plus viewer's own echoed raw string only when `viewerID == playerID`). `canonical_id`, `canonical`, `aliases`, valid answer pools, and other players' raw strings never leave `internal/games/krillion`.
* **Win Condition:** Solo/Daily `score >= 350`; MP `rank == 1 && score > 0`.
* **`UsedIDs`:** The 7 prompt IDs for solo replay avoidance. `MergeExtraStats`: returns `existing` unchanged.

### 9.5 Word Bomb (`internal/games/wordbomb/`)

* **Files:** `config.go`, `index.go`, `plugin.go`, `state.go`, `view.go`
* **Constructor:** `func New(ds *dataset.WordBombData) *Plugin`
* **Metadata:** `Slug: "wordbomb"`, `MinPlayers: 2`, `MaxPlayers: 8`, `SupportsSolo: true`, `SupportsDaily: false`, `SoloHasWinCondition: false`, `ThemeSlug: "wordbomb"`.
* **Precomputed Fragment Index (`index.go`):**
  ```go
  type FragmentIndex struct { /* read-only 2- and 3-letter substring -> sorted word indices */ }
  func BuildFragmentIndex(ds *dataset.WordBombData) *FragmentIndex
  func (idx *FragmentIndex) PickFragment(rng *rand.Rand, used map[string]struct{}, minCandidates int) (string, bool)
  // Fallback: minCandidates -> 5 -> 1 -> ("", false) meaning dictionary exhausted.
  ```
* **Config:** `starting_lives` (default `3`, range `1..3`), `initial_fuse_ms` (default `10000`, range `6000..15000`), `difficulty` (`"easy"`=50 | `"normal"`=20 | `"hard"`=8 `min_candidates`), `alphabet_mode` (`"21"` default excluding Q,V,X,Y,Z | `"26"`).
* **Fuse formula:** `max(3500, initial_fuse_ms - turn_index * 250)` where `turn_index` increments after every completed turn (accepted word or explosion).
* **Actions:**
  * `typing` (`{ "draft": string }`): active player only, capped at `64` ASCII chars, throttled `~10 Hz`; returns `Transition{ State: state, SkipCheckpoint: true, Events: [ { Type: "typing_update", ... } ] }` without mutating durable match state or incrementing durable `seq`.
  * `submit_word` (`{ "word": string }`): checks dictionary membership, substring containment, and not previously used. Exact fragment allowed only if it is an unused valid word. Updates 21/26-letter checklist; completing it restores `+1` life (capped at `3`) and resets the checklist even if already at max lives.
* **Modes & Extra Stats:**
  * Solo Survival: `HasWinCondition = false`, `score = accepted_words`. `MergeExtraStats` updates `extra.best_word_streak = max(existing, playerStats.best_word_streak)`.
  * MP: `score = accepted_words`; ranking is reverse elimination order -> `lives_remaining` desc -> `accepted_words` desc -> tie. Dictionary exhaustion ends match cleanly with all surviving players tied at rank 1.

### 9.6 Higher / Lower (`internal/games/higherlower/`)

* **Files:** `config.go`, `plugin.go`, `state.go`, `view.go`
* **Constructor:** `func New(ds *dataset.HigherLowerData) *Plugin`
* **Metadata:** `Slug: "higherlower"`, `MinPlayers: 2`, `MaxPlayers: 12`, `SupportsSolo: true`, `SupportsDaily: false`, `SoloHasWinCondition: false`, `ThemeSlug: "higherlower"`.
* **Config:** `deck` (`"mixed"` or specific deck ID), `variant` (`"showdown"` default | `"elimination"`), `round_ms` (default `10000`, range `5000..20000`).
* **Actions:**
  * `pick` (`{ "choice": "higher" | "lower" }`): exact ties always count as correct. Picks with `elapsed_ms > round_ms` are treated as timeouts (`0` pts).
  * `next_round` (Solo only during `reveal` phase): advances immediately instead of waiting for `1.5s` auto-advance.
* **Pair Progression:** Always draws `(Item A, Item B)` from the **same deck and metric** with `A.id != B.id`. Single-deck Solo Endless chains `B -> A`. Mixed Endless, Showdown, and Elimination draw independent same-deck pairs each round. Exhausted decks reshuffle deterministically excluding the immediately preceding item(s).
* **Scoring & Reveal Boundary:**
  * Item B's numeric `value` is omitted from `ViewForPlayer` until the `reveal` phase.
  * Speed score per correct pick: `100 + floor(50 * max(0, round_ms - elapsed_ms) / round_ms)`.
  * Solo Endless: `HasWinCondition = false`, `score = longest consecutive correct chain`.
  * MP Showdown: 10 rounds; ranking = total score desc -> correct count desc -> sum `elapsed_ms` on correct picks asc -> tie.
  * MP Elimination: wrong/timeout eliminates (all remaining survive if everyone misses on the same round); `rounds_survived = r - 1` (or `total_rounds_played` if surviving at end); `score = correct_picks * 100 + cumulative_speed_bonus`; ranking = `rounds_survived` desc -> `cumulative_speed_bonus` desc -> tie.

---

## 10. Stats Persistence Layer (`internal/stats/`)

```go
// internal/stats/store.go
package stats

type ReserveDailyInput struct {
    UserID    uuid.UUID
    GameSlug  string
    PlayDate  string // YYYY-MM-DD UTC
    MatchID   uuid.UUID
    Seed      int64
    Config    json.RawMessage
    StartedAt time.Time
}

type ReserveDailyResult struct {
    Inserted        bool
    ExistingMatchID uuid.UUID
    ExistingStatus  string // "in_progress" | "finished" | "abandoned"
}

type FinishMatchInput struct {
    MatchID     uuid.UUID
    GameSlug    string
    Mode        game.Mode
    RoomCode    *string
    Seed        int64
    Config      json.RawMessage
    StartedAt   time.Time
    FinishedAt  time.Time
    PlayDate    string // non-empty only for daily
    Result      *game.MatchResult
    MergeExtra  func(existing, playerStats json.RawMessage) (json.RawMessage, error)
}

type FinishMatchOutput struct {
    Persisted       bool
    PersonalStreaks map[uuid.UUID]int // Updated current_streak (or daily_streak for daily) per surviving player
}

type GameStatRow struct {
    GameSlug        string          `json:"game_slug"`
    GamesPlayed     int             `json:"games_played"`
    Wins            int             `json:"wins"`
    CurrentStreak   int             `json:"current_streak"`
    BestStreak      int             `json:"best_streak"`
    BestScore       int             `json:"best_score"`
    DailyStreak     int             `json:"daily_streak"`
    BestDailyStreak int             `json:"best_daily_streak"`
    LastDailyDate   *string         `json:"last_daily_date,omitempty"`
    Extra           json.RawMessage `json:"extra"`
    DailyStatus     *string         `json:"daily_status,omitempty"` // Today's UTC daily_completions status
}

type RecentMatchRow struct {
    MatchID    uuid.UUID       `json:"match_id"`
    GameSlug   string          `json:"game_slug"`
    Mode       string          `json:"mode"`
    RoomCode   *string         `json:"room_code,omitempty"`
    Rank       int             `json:"rank"`
    Score      int             `json:"score"`
    Won        bool            `json:"won"`
    Stats      json.RawMessage `json:"stats"`
    FinishedAt *time.Time      `json:"finished_at,omitempty"`
    // Note: seed is intentionally never selected or serialized.
}

type LeaderboardEntry struct {
    Rank        int    `json:"rank"`
    UserID      uuid.UUID `json:"user_id"`
    Username    string `json:"username"`
    DisplayName string `json:"display_name"`
    AvatarColor string `json:"avatar_color"`
    BestScore   int    `json:"best_score"`
    Wins        int    `json:"wins"`
    BestStreak  int    `json:"best_streak"`
    GamesPlayed int    `json:"games_played"`
}

type Store struct { pool *pgxpool.Pool }
func NewStore(pool *pgxpool.Pool) *Store
func (s *Store) ReserveDaily(ctx context.Context, in ReserveDailyInput) (ReserveDailyResult, error)
func (s *Store) AbandonDailyIfMissing(ctx context.Context, userID uuid.UUID, gameSlug, playDate string, matchID uuid.UUID) error
func (s *Store) FinishMatch(ctx context.Context, in FinishMatchInput) (FinishMatchOutput, error)
func (s *Store) GetUserStats(ctx context.Context, userID uuid.UUID, todayUTC string, limit int) ([]GameStatRow, []RecentMatchRow, error)
func (s *Store) GetLeaderboard(ctx context.Context, gameSlug string) ([]LeaderboardEntry, error)

// internal/stats/service.go
type Service struct { store *Store; registry *game.Registry }
func NewService(store *Store, registry *game.Registry) *Service
func (s *Service) FinishMatch(ctx context.Context, in FinishMatchInput) (FinishMatchOutput, error) // Looks up Plugin.MergeExtraStats by slug (no branching)
func (s *Service) ReserveDaily(ctx context.Context, in ReserveDailyInput) (ReserveDailyResult, error)
func (s *Service) AbandonDailyIfMissing(ctx context.Context, userID uuid.UUID, gameSlug, playDate string, matchID uuid.UUID) error
func (s *Service) GetMe(ctx context.Context, userID uuid.UUID, now time.Time, limit int) ([]GameStatRow, []RecentMatchRow, error)
func (s *Service) GetLeaderboard(ctx context.Context, gameSlug string) ([]LeaderboardEntry, error)
```

**Transaction guarantees in `FinishMatch`:**
1. Idempotency: for `daily`, `UPDATE matches SET status='finished', finished_at=$2, metadata=$3 WHERE id=$1 AND status='in_progress'`; for `solo`/`multiplayer`, `INSERT INTO matches (...) VALUES (...) ON CONFLICT (id) DO NOTHING`. If `RowsAffected() == 0`, commit as no-op.
2. Deleted-user guard: `SELECT id FROM users WHERE id = ANY($1) FOR KEY SHARE` over all `Result.Players` user IDs. Exclude missing IDs while keeping plugin-computed `rank`, `score`, `won`. If zero surviving users remain, roll back.
3. Insert surviving `match_players`, update `daily_completions` (`score`, `status='finished'` for daily), upsert `user_game_stats`:
   * Always: `games_played += 1`, `best_score = GREATEST(best_score, score)`, `extra = MergeExtra(existing, stats)`.
   * Only when `Result.HasWinCondition == true`: update `wins`, `current_streak`, `best_streak`.
   * Only when `Mode == ModeDaily`: if `last_daily_date IS NULL OR last_daily_date < play_date`, advance `daily_streak` (`+1` if `last_daily_date == play_date - 1`, else `1`), update `best_daily_streak` and `last_daily_date`.

---

## 11. Room Manager, Solo Lifecycle & Single-Writer Actors (`internal/room/`)

### 11.1 `internal/room/code.go` & `internal/room/scoreboard.go`

```go
// code.go
const CodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ" // 31 unambiguous chars (no 0/O/1/I/L)
const CodeLength = 4
func GenerateCode() (string, error) // crypto/rand uniform rejection-sampled

// scoreboard.go
func ComputeSessionDeltas(results []game.PlayerResult, activeCount int) map[uuid.UUID]int
// base = max(0, activeCount - r.Rank + 1); bonus = 1 if r.Won else 0; delta = base + bonus
```

### 11.2 `internal/room/types.go`

```go
package room

const (
    ActionQueueCap   = 256
    MaxRoomOccupancy = 16
    MaxHostedRooms   = 5
    MaxSoloSessions  = 5
    KickCooldown     = 5 * time.Minute
)

type ActionCommand struct {
    UserID  uuid.UUID
    Type    string
    Payload json.RawMessage
    ReplyCh chan error // Optional synchronous error reply for lobby/validation errors
}

type ControlKind int

const (
    CtrlTick ControlKind = iota
    CtrlUserConnected
    CtrlUserDisconnected
    CtrlGraceExpired
    CtrlLeave
    CtrlKick
    CtrlUserDeleted
    CtrlShutdown
)

type ControlCommand struct {
    Kind   ControlKind
    UserID uuid.UUID
    At     time.Time
    Done   chan error
}

type PlayerSnapshot struct {
    UserID      uuid.UUID             `json:"user_id"`
    Username    string                `json:"username"`
    DisplayName string                `json:"display_name"`
    AvatarColor string                `json:"avatar_color"`
    Status      redisstore.SeatStatus `json:"status"`
    Ready       bool                  `json:"ready"`
    JoinSeq     uint64                `json:"join_seq"`
    IsHost      bool                  `json:"is_host"`
}

type RoomSnapshot struct {
    Code          string                `json:"code,omitempty"`
    SessionID     *uuid.UUID            `json:"session_id,omitempty"`
    Mode          game.Mode             `json:"mode"`
    Status        redisstore.RoomStatus `json:"status"`
    HostID        uuid.UUID             `json:"host_id"`
    SelectedGame  string                `json:"selected_game"`
    GameConfig    json.RawMessage       `json:"game_config"`
    Players       []PlayerSnapshot      `json:"players"`
    SessionScores map[uuid.UUID]int     `json:"session_scores"`
    Seq           uint64                `json:"seq"`
    GameState     json.RawMessage       `json:"game_state,omitempty"`
    ServerNowMs   int64                 `json:"server_now_ms"`
}
```

### 11.3 `internal/room/actor.go`

Each room or solo session runs a single goroutine `Actor.run(ctx)`.

* **`actionCh`:** buffered `chan ActionCommand` with capacity `256`. `EnqueueAction` uses non-blocking `select { case a.actionCh <- cmd: return nil; default: return apperr.New(apperr.CodeActorOverloaded, ...) }`.
* **`controlQueue`:** mutex-protected unbounded FIFO slice of `ControlCommand` paired with buffered `controlWake chan struct{}` (size `1`). Control signals (ticks, connects, disconnects, grace expiry, leaves, kicks, user deletion, shutdown) are **never dropped**.
* **Loop priority:** Each iteration drains `controlQueue` first, then checks `nextTickTimer.C`, then reads one item from `actionCh`.
* **Checkpointing:**
  * Transitions with `SkipCheckpoint == true`: do **not** overwrite durable `state`, do **not** increment `seq`, do **not** write Redis, and publish events with `Envelope{ Ephemeral: true }`.
  * Durable transitions: serialize `MarshalState`, write Redis checkpoint, and only after Redis succeeds commit in-memory state, increment `seq`, and publish to Redis Pub/Sub. If Redis fails, keep prior state untouched and emit WS `error` (`redis_unavailable`).
* **Grace & Idle Timers:**
  * Multiplayer rooms run per-user reconnect grace timers (`SPIEL_RECONNECT_GRACE`) and an all-disconnected mid-match timer (terminates match as `abandoned` if zero players return).
  * Solo and Daily actors are explicitly **exempt** from reconnect grace forfeit and all-disconnected abandon timers; only `SPIEL_ROOM_IDLE_TTL` closes idle sessions.
* **Host Migration (all room states):** prefers remaining `connected` active players (lowest `join_seq`), then `reconnecting` active players (lowest `join_seq`), then during `playing` falls back to `spectating`/`forfeited` (`connected` before `reconnecting`, lowest `join_seq`).
* **Match Finish:** Calls `stats.Service.FinishMatch` (idempotent on `current_match_id`), updates `session_scores` for multiplayer (`N >= 2`), transitions to `postmatch`, checkpoints Redis, and publishes one shared `match.finished` envelope with `PersonalStreaks` populated internally (stripped by `ws.Hub` before client delivery).

### 11.4 `internal/room/manager.go`, `solo.go`, `recovery.go`

```go
type RoomPreview struct {
    Code         string                `json:"code"`
    Status       redisstore.RoomStatus `json:"status"`
    SelectedGame string                `json:"selected_game"`
    PlayerCount  int                   `json:"player_count"`
    MaxOccupancy int                   `json:"max_occupancy"`
    HostName     string                `json:"host_name"`
}

type SoloStartResult struct {
    SessionID uuid.UUID `json:"session_id"`
    Resumed   bool      `json:"resumed"`
}

type Manager struct { /* rooms map, solos map, registry, roomStore, soloStore, pubsub, stats, cfg, logger */ }

func NewManager(deps ManagerDeps) *Manager
func (m *Manager) Recover(ctx context.Context) error
func (m *Manager) Shutdown(ctx context.Context) error

// Room operations
func (m *Manager) CreateRoom(ctx context.Context, host auth.User) (string, error)
func (m *Manager) GetRoomPreview(ctx context.Context, code string) (*RoomPreview, error)
func (m *Manager) JoinRoom(ctx context.Context, code string, user auth.User) (*RoomSnapshot, string, error)
func (m *Manager) GetRoomActor(code string) (*Actor, bool)

// Solo & Daily operations (solo.go)
func (m *Manager) StartOrResumeSolo(ctx context.Context, user auth.User, slug string, mode game.Mode, rawConfig json.RawMessage) (*SoloStartResult, error)
func (m *Manager) JoinSolo(ctx context.Context, sessionID uuid.UUID, user auth.User) (*RoomSnapshot, string, error)
func (m *Manager) GetSoloActor(sessionID uuid.UUID) (*Actor, bool)

// Revocation hook
func (m *Manager) HandleUserDeleted(ctx context.Context, userID uuid.UUID)
```

* **Atomic daily reservation (`solo.go`):**
  1. Write initial Redis solo keys (`spiel:solo:{session_id}` and `:match`) with `current_match_id = session_id`, deterministic `current_match_seed`, and `current_match_started_at`. On Redis failure, return `503 redis_unavailable` with zero DB rows created.
  2. Call `stats.ReserveDaily` (single PG txn inserting `matches` + `daily_completions ... ON CONFLICT DO NOTHING`).
  3. If inserted: spawn actor and return `201 { session_id, resumed: false }`.
  4. On conflict: best-effort delete unused Redis keys; check existing status (`finished`/`abandoned` -> `409`); if `in_progress`, check `soloStore.ExistsBoth` (Redis error -> `503` without abandoning; both exist -> `200 { session_id: existing, resumed: true }`; either missing -> `AbandonDailyIfMissing` + `409 daily_abandoned`).
* **Per-user caps:** Tracked in memory by `Manager` (single authoritative server process) and rebuilt during `Recover(ctx)` to enforce `5` hosted rooms (`429 too_many_rooms`) and `5` active non-daily solo sessions (`429 too_many_sessions`).
* **Restart recovery (`recovery.go`):** Uses `SCAN` (`ScanRoomCodes`, `ScanSessionIDs`). Resets multiplayer `connected` seats to `reconnecting` with `disconnected_at = now` and `tab_count = 0`. Skips grace forfeit for solo/daily. Advances overdue timers in a loop calling `plugin.OnTick(state, now)` while `NextTickAt != nil && !NextTickAt.After(now) && !Finished`. Discards corrupted snapshots cleanly.

---

## 12. WebSocket Layer (`internal/ws/`)

### 12.1 `internal/ws/protocol.go`

```go
package ws

const (
    MaxFrameBytes       = 16 * 1024 // 16 KiB -> close 1009
    MaxMsgsPerSecond    = 20
    KeepaliveInterval   = 25 * time.Second
    MaxTabsPerUserScope = 3

    CloseSessionRevoked websocket.StatusCode = 4001
    CloseKicked         websocket.StatusCode = 4003
)

// Client -> Server message types
const (
    MsgLobbySelectGame    = "lobby.select_game"
    MsgLobbySetReady      = "lobby.set_ready"
    MsgLobbyStart         = "lobby.start"
    MsgLobbyReturnToLobby = "lobby.return_to_lobby"
    MsgLobbyKick          = "lobby.kick"
    MsgLobbyLeave         = "lobby.leave"
    MsgGameAction         = "game.action"
    MsgPing               = "ping"
)

// Server -> Client message types
const (
    MsgRoomSnapshot  = "room.snapshot"
    MsgGameState     = "game.state"
    MsgGameEvent     = "game.event"
    MsgMatchFinished = "match.finished"
    MsgPong          = "pong"
    MsgError         = "error"
)

type ClientMessage struct {
    Type    string          `json:"type"`
    Payload json.RawMessage `json:"payload,omitempty"`
}

type ServerMessage struct {
    Type    string `json:"type"`
    Payload any    `json:"payload"`
}
```

### 12.2 `internal/ws/origin.go`, `client.go`, `hub.go`, `handler.go`

```go
// origin.go
func ValidateOrigin(originHeader string, baseURL *url.URL) error
// Rejects missing, empty, or "null". Matches case-insensitive scheme, hostname, and effective port.

// hub.go
type Hub struct { /* mutex + indexes by sessionHash, userID, scopeKey ("room:XXXX" | "solo:UUID") */ }
func NewHub(logger *slog.Logger) *Hub
func (h *Hub) Register(c *Client) error // Enforces MaxTabsPerUserScope == 3
func (h *Hub) Unregister(c *Client) (remainingTabsForScope int)
func (h *Hub) CloseAll(code websocket.StatusCode, reason string) // Graceful shutdown (1001)
func (h *Hub) DisconnectSession(tokenHash []byte, code websocket.StatusCode, reason string)
func (h *Hub) DisconnectUser(userID uuid.UUID, code websocket.StatusCode, reason string)
func (h *Hub) KickUserFromScope(scopeKey string, userID uuid.UUID, code websocket.StatusCode, reason string)
func (h *Hub) ActiveSessions() []auth.SessionRef
func (h *Hub) DeliverEnvelope(scopeKey string, env redisstore.Envelope)
// Enforces TargetUserID filtering and strips/injects PersonalStreaks as updated_personal_streak on match.finished.

// handler.go
type Handler struct { /* auth, rooms, pubsub, hub, cfg, logger */ }
func NewHandler(deps HandlerDeps) *Handler
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request)
```

**Subscribe-before-snapshot flow in `Handler.ServeHTTP`:**
1. Validate session cookie (`401`), `Origin` (`403`), and mutually exclusive `room` or `solo` query param (`400`).
2. Normalize `room` to uppercase; verify `solo` ownership (`403`/`404`).
3. Check tab cap (`429 too_many_connections`), room existence (`404`), kick cooldown (`403 kicked_cooldown`), occupancy (`409 room_full`).
4. Subscribe to Redis Pub/Sub channel **before** reading snapshot; start buffering envelopes.
5. Upgrade WebSocket, register client with `Hub`, read `RoomSnapshot` (`snapshot_seq`), send `room.snapshot` (and `game.state` if `playing`).
6. Flush buffered envelopes where `ephemeral == true || seq > snapshot_seq`, then stream live.

---

## 13. HTTP API Server (`internal/api/`)

### 13.1 `internal/api/server.go`

```go
package api

type Dependencies struct {
    Config   *config.Config
    DB       *pgxpool.Pool
    Redis    *redisstore.Client
    Auth     *auth.Service
    Limiter  *auth.IPRateLimiter
    Registry *game.Registry
    Stats    *stats.Service
    Rooms    *room.Manager
    WS       *ws.Handler
    WebFS    fs.FS
    Logger   *slog.Logger
}

type Server struct { /* deps + mux */ }

func New(deps Dependencies) *Server
func (s *Server) Handler() http.Handler
```

### 13.2 Route Table

| Method | Pattern | Auth | CSRF Header | Handler File |
| --- | --- | --- | --- | --- |
| `POST` | `/api/auth/login` | Public | Required | `auth_handlers.go` |
| `POST` | `/api/auth/logout` | Session | Required | `auth_handlers.go` |
| `GET` | `/api/auth/me` | Session | N/A | `auth_handlers.go` |
| `GET` | `/api/games` | Session | N/A | `games_handlers.go` |
| `GET` | `/api/stats/me` | Session | N/A | `stats_handlers.go` |
| `GET` | `/api/leaderboard/{slug}` | Session | N/A | `stats_handlers.go` |
| `POST` | `/api/rooms` | Session | Required | `room_handlers.go` |
| `GET` | `/api/rooms/{code}` | Session | N/A | `room_handlers.go` |
| `POST` | `/api/solo/{slug}` | Session | Required | `solo_handlers.go` |
| `GET` | `/healthz` | Public | N/A | `health_handlers.go` |
| `GET` | `/ws` | Session + Origin | N/A | `ws.Handler` |
| `GET` | `/games/{slug}/game.js` | Public | N/A | `static_handlers.go` (validates slug in `Registry`) |
| `GET` | `/games/{slug}/theme.css` | Public | N/A | `static_handlers.go` (validates slug in `Registry`) |
| `GET` | `/` | Public | N/A | `static_handlers.go` (static assets + SPA fallback; never catches `/api/*` or `/ws`) |

### 13.3 Middleware (`internal/api/middleware.go`)

* **SecurityHeaders:** Sets `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and `Content-Security-Policy: default-src 'self'; connect-src 'self' <cfg.WSOrigin>; img-src 'self' data:; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'`.
* **RequireCSRF:** For mutating `/api/*` methods (`POST`, `PUT`, `PATCH`, `DELETE`), enforces `r.Header.Get("X-Requested-With") == "spiel"`, returning `403 forbidden` otherwise.
* **RequireAuth:** Reads `spiel_session` cookie, validates via `auth.Service.ValidateSession`, injects `*auth.Session` into request context, or returns `401 unauthorized`.
* **AccessLog:** Logs method, path, status, duration, and request ID via `slog` without logging passwords, cookies, tokens, seeds, or Krillion answer payloads.

---

## 14. Frontend Architecture (`web/`)

### 14.1 Embedded Assets (`web/embed.go`)

```go
package web
import "embed"
//go:embed index.html favicon.svg css/* js/* js/components/* games/*
var FS embed.FS
```

### 14.2 Core Shell ES Modules

| File | Exported Contract |
| --- | --- |
| `web/js/dom.js` | `el(tag, attrs, ...children)`, `clear(node)`, `setText(node, text)`. Never uses `innerHTML`, `outerHTML`, `insertAdjacentHTML`, or `document.write`. Never writes inline `style` attributes. |
| `web/js/api.js` | `request(method, path, body)`, `login`, `logout`, `me`, `listGames`, `getMyStats`, `getLeaderboard`, `createRoom`, `getRoomPreview`, `startSolo`. Always sends `X-Requested-With: spiel`. |
| `web/js/ws.js` | `SpielSocket` class: connects to `/ws?room=<code>` or `/ws?solo=<id>`, tracks `seq` ordering, sends `ping` for server clock-offset calculation, reconnects with exponential backoff, dispatches `room.snapshot`, `game.state`, `game.event`, `match.finished`, `error`. |
| `web/js/audio.js` | `playCue(name)`, `isMuted()`, `setMuted(bool)`. Web Audio API synthesis only (zero external audio files); mute preference stored in `localStorage`. |
| `web/js/game_host.js` | `mountGame(containerEl, slug, ctx)`: dynamically imports `/games/${slug}/game.js`, attaches `/games/${slug}/theme.css` if absent, sets `data-game="<slug>"` on root, manages `update` / `event` / `unmount` lifecycle. |
| `web/js/router.js` | History API SPA router (`/`, `/login`, `/room/:code`, `/solo/:sessionId`, `/stats`, `/leaderboard/:slug`). |
| `web/js/store.js` | Minimal pub/sub client state store (`user`, `games`, `room`, `gameState`, `muted`). |
| `web/js/main.js` | App bootstrap, auth check, router mount, toast wiring. |

### 14.3 Game Plugin Contract (`web/games/<slug>/game.js`)

```js
export default {
  slug: "wordle", // matches backend Metadata.Slug
  themeClass: "theme-wordle",
  mount(containerEl, ctx) {
    // ctx = { sendAction(type, payload), currentUser, isSpectator, roomMeta, audioCue(name) }
    return {
      update(viewState) {},
      event(evt) {},
      unmount() {},
    };
  },
};
```

**CSP & XSS Rules:**
* `style-src 'self'` forbids inline `style="..."` and `<style>` tags; dynamic visual changes (e.g., Krillion depth color shift, Word Bomb fuse ring, tile flips) use CSS classes and stylesheet-backed transitions or SVG attributes / CSS data attributes.
* `prefers-reduced-motion` is honored across `web/css/` and all `web/games/*/theme.css` files.
* Mobile layouts target `100dvh` with touch targets `>= 44px`.

---

## 15. Test Framework Setup (m0) & `tests/` Discovery Conventions

### 15.1 Milestone m0 Test Framework Setup

Spiel uses Go's built-in `testing` package as its primary test framework with zero mandatory third-party assertion libraries or Node runners.

1. **Test Tiers via Go Build Tags:**
   * **Unit & Static Audits (default, no build tag):** Pure Go, zero external services, runs in seconds via `go test -race ./...`.
   * **Integration (`//go:build integration`):** Requires PostgreSQL 17 and Redis 7 (from `compose.yml` or CI services). Runs via `go test -race -tags=integration ./tests/integration/...`.
   * **End-to-End (`//go:build e2e`):** Full-stack HTTP + WebSocket + compiled CLI binary tests against PostgreSQL 17 and Redis 7. Runs via `go test -race -tags=e2e ./tests/e2e/...`.
2. **Test Service Environment Variables:**
   * `SPIEL_TEST_DATABASE_URL` (default: `postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable`)
   * `SPIEL_TEST_REDIS_URL` (default: `redis://127.0.0.1:6379/15` - uses DB 15 by default to avoid clobbering dev data in DB 0)
   * `SPIEL_TEST_REQUIRE_SERVICES` (default: unset; when set to `"1"`, unreachable PostgreSQL/Redis fails the test instead of calling `t.Skip`)
3. **Shared Test Harness (`tests/testutil/`, package `testutil`):**
   * `env.go` - `TestConfig(t)` returning deterministic config with test `SPIEL_DAILY_SALT` and fast durations (`ReconnectGrace: 200ms`).
   * `pg.go` - `OpenTestPG(t)` opening an isolated PostgreSQL schema (or truncating tables with `t.Cleanup` drop/cleanup) and running `db.Migrate`.
   * `redis.go` - `OpenTestRedis(t)` connecting to DB 15 (or unique test key prefix) with `t.Cleanup` cleanup.
   * `ws.go` - `DialTestWS(t, url, cookie, origin)` wrapping `github.com/coder/websocket` with typed envelope send/expect helpers and timeouts.
   * `clock.go` - `FakeClock` providing deterministic `Now()` and `Advance(d)` for plugin/actor tests without `time.Sleep`.
   * `fixtures.go` - `LoadTestBundle(t)` loading minimal deterministic datasets from `tests/testdata/`.
   * `dummyplugin.go` - `NewDummyPlugin(slug)` implementing `game.Plugin` to prove core extensibility without touching core packages.
4. **m0 Bootstrapping Checklist:**
   * Create `go.mod` (`module spiel`, `go 1.23`) and `compose.yml` (PostgreSQL 17 + Redis 7 with healthchecks matching `spec.md` Section 11).
   * Create `tests/testutil/` skeleton and minimal `tests/testdata/` files.
   * Create `tests/unit/m0_smoke_test.go` verifying Go module builds, `tests/testdata/` loads cleanly, `dummyplugin` registers in `game.Registry`, and `tests/unit/arch/imports_test.go` runs green from day one.
   * Verify `go test -race ./...` passes cleanly with zero running Docker services.
5. **UI / Browser Testing (Zero Node Dependency in Go Tests):**
   * Static DOM/XSS/CSP hygiene is enforced in pure Go by `tests/unit/web/security_test.go` (scans `web/` for `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, inline `<script>`, and `style="..."`).
   * Optional Playwright viewport smoke checks (`375x667` mobile, `1440x900` desktop) live under `tests/e2e/ui/` and are documented in `tests/e2e/ui/README.md`, never required by `go test`.

### 15.2 `tests/` Discovery Conventions

* **Directory mapping:**
  * `tests/unit/<area>/` - Black-box unit tests (no build tag).
  * `tests/integration/<area>/` - Real PostgreSQL/Redis tests (`//go:build integration`).
  * `tests/e2e/<area>/` - Full-stack HTTP/WS/CLI tests (`//go:build e2e`).
  * `tests/testutil/` - Reusable helpers only (no `*_test.go` files).
  * `tests/testdata/` - Deterministic valid and invalid fixture files.
* **File naming:** `<subject>_test.go` (e.g., `eval_test.go`, `krillion_zero_leak_test.go`, `imports_test.go`).
* **Package naming:** External black-box packages named `<area>_test` (e.g., `package wordle_test`, `package arch_test`) importing `spiel/internal/...` so tests exercise public contracts. White-box tests for unexported helpers may live in `internal/<pkg>/*_test.go` as `package <pkg>`.
* **Test function naming:** `Test<Component>_<Behavior>(t *testing.T)` with scenario subtests via `t.Run("<scenario>", ...)`.
* **Determinism rule:** Game logic and actor timer tests must use explicit `int64` seeds and `FakeClock` / explicit `time.Time` values (no `time.Sleep` assertions for game timers).
* **Discovery commands:**

| Tier | Command | External Services Required |
| --- | --- | --- |
| Unit & static audits | `go test -race ./...` | None |
| Integration | `go test -race -tags=integration ./tests/integration/...` | PostgreSQL 17, Redis 7 |
| End-to-End | `go test -race -tags=e2e ./tests/e2e/...` | PostgreSQL 17, Redis 7 |
| All Go tests (CI strict) | `SPIEL_TEST_REQUIRE_SERVICES=1 go test -race -tags="integration e2e" ./...` | PostgreSQL 17, Redis 7 |

---

## 16. Traceability to `spec.md` V1 Verification Checklist

| `spec.md` Section 12 Item | Primary Test File(s) |
| --- | --- |
| Modularity audit (zero `internal/games/*` imports in core; dummy plugin launchable) | `tests/unit/arch/imports_test.go`, `tests/unit/m0_smoke_test.go` |
| Private auth & WS security (401/403, Origin, solo ownership, revocations, rate limit, dummy hash) | `tests/unit/ws/origin_test.go`, `tests/unit/auth/password_test.go`, `tests/unit/auth/ratelimit_test.go`, `tests/integration/auth/revocation_test.go`, `tests/e2e/api/security_test.go` |
| Krillion zero-answer-leak test (HTTP/WS/DOM/DB/logs + no `matches.seed`) | `tests/e2e/games/krillion_zero_leak_test.go`, `tests/unit/games/krillion/plugin_test.go` |
| Krillion collision, anti-probing & fuzzy guard | `tests/unit/games/krillion/normalize_test.go`, `tests/unit/games/krillion/matcher_test.go`, `tests/unit/games/krillion/plugin_test.go` |
| Wordle exact evaluation & spoiler-free race | `tests/unit/games/wordle/eval_test.go`, `tests/unit/games/wordle/plugin_test.go`, `tests/e2e/games/wordle_race_test.go` |
| Word Bomb determinism & fairness | `tests/unit/games/wordbomb/index_test.go`, `tests/unit/games/wordbomb/plugin_test.go`, `tests/e2e/games/wordbomb_match_test.go` |
| Higher/Lower ties & modes | `tests/unit/games/higherlower/plugin_test.go`, `tests/e2e/games/higherlower_match_test.go` |
| Reconnect & host migration (incl. solo/daily grace exemption & restart recovery) | `tests/integration/room/lifecycle_test.go`, `tests/integration/room/recovery_test.go` |
| Mobile & desktop ergonomics + DOM/XSS/CSP safety | `tests/unit/web/security_test.go`, `tests/e2e/ui/README.md` |
