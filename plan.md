# Spiel: Implementation Plan

**Stage:** `planning`
**Sources of Truth:** [spec.md](file:///home/sp/battlestation/spiel/spec.md), [architecture.md](file:///home/sp/battlestation/spiel/architecture.md)
**Target Binary:** `CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel` (Go 1.23+, zero Node/bundler dependency)

---

## Global Rules & Build Strategy

* **Strict Plugin Isolation:** `internal/game`, `internal/room`, `internal/ws`, `internal/api`, `internal/stats`, `internal/auth`, `internal/db`, and `internal/redisstore` never import `internal/games/*` or branch on game slug literals (`"wordle"`, `"krillion"`, `"wordbomb"`, `"higherlower"`). Verified from `m0` onward by `tests/unit/arch/imports_test.go`.
* **Zero Secret Leakage:** All state broadcasts go through `Plugin.ViewForPlayer`. Krillion never discloses answer pools, canonical names, aliases, or other players' raw inputs in any HTTP response, WebSocket frame, DB column, log, or DOM node. `matches.seed` and `current_match_seed` are never serialized to clients.
* **Single-Writer Room Concurrency:** Each room/solo session runs one `room.Actor` goroutine with bounded `actionCh` (capacity `256`, non-blocking drop with `actor_overloaded`) and an unbounded FIFO control queue for ticks, disconnects, leaves, kicks, revocations, and shutdown.
* **CSP & XSS Hygiene:** `style-src 'self'` blocks inline styles and `<style>` tags; dynamic DOM rendering uses `textContent` and safe DOM helpers only (no `innerHTML`, `outerHTML`, `insertAdjacentHTML`, or `document.write`).
* **Build / Lint / Test Commands:**
  * Build: `CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel`
  * Lint: `go vet -tags="integration e2e" ./...`
  * Test compile: `go test -tags="integration e2e" -run=^$ ./...`
  * Unit tests (no services): `go test -race ./...`
  * Integration tests: `go test -race -tags=integration ./tests/integration/...`
  * E2E tests: `go test -race -tags=e2e ./tests/e2e/...`
  * All tests: `go test -race -tags="integration e2e" ./...` (CI strict: prefix with `SPIEL_TEST_REQUIRE_SERVICES=1`)

---

## m0: Bootstrap Go module, compose stack, and test harness

Establish the buildable Go module, local Docker service definitions, core `internal/game` plugin contract, deterministic test fixtures, shared test utilities, and day-one architectural AST enforcement.

### Deliverables

* `go.mod` (`module spiel`, `go 1.23`) and `go.sum` with approved pure-Go dependencies:
  * `github.com/google/uuid`
  * `github.com/jackc/pgx/v5`
  * `github.com/redis/go-redis/v9`
  * `github.com/coder/websocket`
  * `golang.org/x/crypto`
  * `golang.org/x/term`
  * `golang.org/x/text`
* `compose.yml` matching `spec.md` Section 11 (`postgres:17-alpine` and `redis:7-alpine` with `--maxmemory 128mb --maxmemory-policy noeviction` and healthchecks).
* `cmd/spiel/main.go` minimal compiling stub (wired to `internal/cli` in `m2`).
* `internal/game/`:
  * `types.go` (`Mode`, `Metadata`, `ConfigField`, `ConfigOption`, `MatchPlayer`, `MatchInitContext`, `State`, `Action`, `RoomEvent`, `Transition`, `PlayerResult`, `MatchResult`)
  * `config_schema.go` (schema helpers/types for plugin validation)
  * `plugin.go` (`Plugin` interface including `MergeExtraStats` and `UnmarshalState`)
  * `registry.go` (`Registry` with deterministic `List`, `Slugs`, duplicate/malformed slug rejection)
  * `seed.go` (`RandomSeed`, `DailySeed` using HMAC-SHA256 first 8 bytes big-endian masked by `math.MaxInt64`)
* `tests/testdata/`:
  * `wordle/answers.txt`, `wordle/guesses.txt`
  * `krillion/pack.json`
  * `wordbomb/words.txt`
  * `higherlower/deck.json`
  * `invalid/krillion_dup_norm.json`, `invalid/krillion_bad_tier.json`, `invalid/higherlower_few_items.json`, `invalid/wordle_short.txt`
* `tests/testutil/`:
  * `clock.go` (`FakeClock`)
  * `dummyplugin.go` (`NewDummyPlugin(slug)` implementing `game.Plugin`)
  * `ws.go` (`DialTestWS` wrapper around `github.com/coder/websocket` with typed envelope helpers and timeouts)
  * `env.go`, `pg.go`, `redis.go`, `fixtures.go` compiling skeletons (wired to `internal/config`, `internal/db`, `internal/redisstore`, and `internal/dataset` in `m1` and `m3`)
* `tests/unit/m0_smoke_test.go` verifying module build, `testdata/` presence, `DummyPlugin` registration in `game.Registry`, and `DailySeed` determinism.
* `tests/unit/arch/imports_test.go` AST audit enforcing forbidden import rules and zero concrete game slug literals in core packages (handles not-yet-created packages gracefully and audits every existing package strictly).

### Verification

* `CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel` succeeds.
* `go test -race ./...` passes with zero running Docker services.

---

## m1: Core config, error codes, PostgreSQL, and Redis stores

Implement centralized error codes, strict environment configuration loading and fail-fast validation, PostgreSQL 17 schema migrations, and Redis 7 state/PubSub storage primitives.

### Deliverables

* `internal/apperr/errors.go` defining all 25 standard error codes from `spec.md` Section 9, `Error` struct with optional `RetryAfter`, helpers (`New`, `Wrap`, `WithRetryAfter`, `As`, `HTTPStatusFor`).
* `internal/config/config.go` implementing `LoadServeConfig`, `LoadUserCLIConfig`, `ValidateServe` (strict `SPIEL_BASE_URL` origin check without path/query/fragment/userinfo, `SPIEL_DAILY_SALT >= 32` UTF-8 bytes, `SPIEL_DB_MAX_CONNS` in `2..25`, positive durations, HTTPS + insecure cookie warning), `EffectivePort`, and per-request `ExtractClientIP` (`netip.ParseAddr`, rejects multi-value headers with warning and socket fallback).
* `internal/db/migrations/001_init.sql` creating `schema_migrations`, `users`, `sessions`, `matches`, `match_players`, `user_game_stats`, `daily_completions` and all required indexes and check constraints.
* `internal/db/postgres.go` (`Open` with `pgxpool` cap) and `internal/db/migrate.go` (embedded SQL migrations protected by `pg_advisory_xact_lock`, idempotent execution).
* `internal/redisstore/keys.go`, `internal/redisstore/client.go` (`Open`, `Ping`, `Close`, `IsNotFound`, `WrapUnavailable`), `internal/redisstore/room_store.go` (`TryCreateRoom` with `SET NX` + TTL, `Load*`, `SaveCheckpoint`, `SetKick`, `DeleteKick`, `RefreshTTL`, `DeleteRoom`, `ScanRoomCodes` using `SCAN` never `KEYS`), `internal/redisstore/solo_store.go` (`Create`, `Load`, `LoadMatchState`, `SaveCheckpoint`, `ExistsBoth` distinguishing Redis errors from missing keys, `RefreshTTL`, `Delete`, `ScanSessionIDs` filtering meta keys only), `internal/redisstore/pubsub.go` (`Envelope`, `RevocationEvent`, `PublishEnvelope`, `PublishRevocation`, `Subscribe`).
* Wire `tests/testutil/env.go` (`TestConfig` using `config.Config`), `tests/testutil/pg.go` (`OpenTestPG` using isolated schema or table truncation + `db.Migrate` + `SPIEL_TEST_REQUIRE_SERVICES` handling), and `tests/testutil/redis.go` (`OpenTestRedis` targeting DB 15 with cleanup + `SPIEL_TEST_REQUIRE_SERVICES` handling).
* Unit and integration tests: `tests/unit/config/config_test.go`, `tests/integration/db/migrate_test.go`, `tests/integration/redis/store_test.go`.

### Acceptance Criteria

* All config validation edge cases pass; invalid URLs, short salts, bad pool caps, and zero/negative durations fail fast.
* Migrations run idempotently on fresh and existing databases; FK cascades and CHECK constraints match `spec.md` Section 6.1.
* Redis `SET NX`, sliding TTLs, `SCAN`-only discovery, `ExistsBoth` error-vs-missing distinction, and Pub/Sub envelope round-trips pass against Redis 7.
* `imports_test.go` remains green (no forbidden imports).

---

## m2: Authentication, rate limiting, revocations, and CLI

Implement Argon2id password hashing with concurrency semaphore and dummy-hash timing defense, session management, LRU-bounded IP rate limiting, Redis revocation/revalidation, and the CLI-only account provisioning commands.

### Deliverables

* `internal/auth/avatar.go` (`AvatarColorForUsername` deterministic pick from accessible palette).
* `internal/auth/password.go` (Argon2id `32 MiB`, `iterations=3`, `parallelism=1`, 16-byte salt, 32-byte key; 2-slot semaphore with `250ms` acquire timeout returning `503 auth_busy` + `Retry-After: 1`; `8..128` byte bounds on set, instant `401` reject above 128 bytes on login; precomputed dummy hash via `VerifyDummy`).
* `internal/auth/session.go` (`spiel_session` cookie constant, 32-byte `crypto/rand` base64url token, SHA-256 token hashing).
* `internal/auth/ratelimit.go` (`IPRateLimiter` token bucket `5 req/min`, burst `10`, capped at `10,000` IPs with `10m` idle eviction and LRU eviction when full).
* `internal/auth/service.go` (`Login`, `Logout`, `ValidateSession`, `ValidateSessionByHash`, `CleanupExpiredSessions`, `SetSessionCookie`, `ClearSessionCookie`, `AddUser`, `SetPassword`, `DeleteUser`, `ListUsers`; publishes `passwd` and `delete` revocations to `spiel:auth:revocations` when Redis Pub/Sub is configured).
* `internal/auth/revocation.go` (`RevocationHandler` interface, `SessionRef`, `Revalidator` subscribing to `spiel:auth:revocations` and polling PostgreSQL every `30s` with `expires_at > NOW()`).
* `internal/cli/cli.go` (subcommand dispatch for `user` and placeholder `serve` completed in `m7`) and `internal/cli/user.go` (`add`, `passwd`, `delete`, `list`; enforces `term.IsTerminal` + `term.ReadPassword`, fails fast non-zero on non-TTY stdin, validates `display_name` `1..64` UTF-8 chars and password `8..128` UTF-8 bytes).
* Wire `cmd/spiel/main.go` to `cli.Run`.
* Tests: `tests/unit/auth/password_test.go`, `tests/unit/auth/ratelimit_test.go`, `tests/unit/auth/avatar_test.go`, `tests/integration/auth/revocation_test.go`, `tests/e2e/cli/cli_test.go`.

### Acceptance Criteria

* Unknown usernames execute dummy Argon2id verification through the semaphore and return generic `401 invalid_credentials`.
* Saturated Argon2id semaphore returns `503 auth_busy` with `Retry-After: 1`.
* `IPRateLimiter` enforces burst/refill, idle expiry, and LRU eviction at `maxEntries`.
* `spiel user add` and `spiel user passwd` fail non-zero without TTY stdin; `passwd` revokes DB sessions and publishes revocation; `delete` cascades DB rows and publishes `delete` revocation.
* `Revalidator` triggers `DisconnectUser` and `HandleUserDeleted` both via Pub/Sub and periodic DB revalidation.

---

## m3: Static datasets, loaders, and startup validation

Bundle static, offline-ready datasets for all four launch games and implement strict startup loaders with `SPIEL_DATA_DIR` fail-fast override (zero silent fallback to embedded assets).

### Deliverables

* `data/wordle/answers.txt` (`>= 365` curated common lowercase 5-letter ASCII words, target ~2,300) and `data/wordle/guesses.txt` (expanded valid-guess dictionary so union `>= len(answers)`).
* `data/krillion/core.json` (valid pack JSON with `>= 7` curated open-ended prompts, pre-tiered canonical answers and aliases across all 6 tiers, zero duplicate normalized collisions within a prompt).
* `data/wordbomb/words.txt` (`>= 10,000` deduplicated lowercase ASCII alphabetic words, length `>= 2`).
* `data/higherlower/countries.json`, `data/higherlower/world_cities.json`, `data/higherlower/peaks.json`, `data/higherlower/cinema.json`, `data/higherlower/science_space.json` (`>= 20` items each, unique IDs, finite numeric values, clear `metric_label`/`unit`/`source`).
* `data/embed.go` embedding `wordle/* krillion/* wordbomb/* higherlower/*`.
* `internal/dataset/loader.go` (`Bundle`, `LoadAll(dataDir, embeddedFS)` reading exclusively from `os.DirFS(dataDir)` when `dataDir != ""` and failing fast on missing/invalid files).
* `internal/dataset/wordle.go`, `internal/dataset/krillion.go` (includes Unicode NFKC/NFD normalization check for duplicate normalized collisions), `internal/dataset/wordbomb.go`, `internal/dataset/higherlower.go`.
* Wire `tests/testutil/fixtures.go` (`LoadTestBundle` loading minimal deterministic datasets from `tests/testdata/`).
* Tests: `tests/unit/dataset/loader_test.go` covering embedded `data.FS`, valid `tests/testdata/`, every invalid fixture in `tests/testdata/invalid/`, and `SPIEL_DATA_DIR` fail-fast behavior.

### Acceptance Criteria

* Real embedded `data.FS` loads cleanly with zero errors and meets every minimum threshold in `spec.md` Section 8.5.
* Invalid `SPIEL_DATA_DIR` overrides fail fast without falling back to embedded data.
* Normalization collision detection catches precomposed/diacritic and article-stripped duplicates in Krillion packs.

---

## m4: Wordle and Krillion game plugins

Implement the `wordle` and `krillion` backend plugins adhering strictly to `game.Plugin`, including deterministic PRNG snapshots, exact evaluation/matching rules, anti-probing controls, collision penalties, and strict disclosure boundaries.

### Deliverables

* `internal/games/wordle/`:
  * `config.go` (`round_seconds` default `180`, range `60..600`, or `0` for untimed)
  * `eval.go` (two-pass exact `EvaluateGuess(target, guess) [5]TileState`)
  * `state.go` (serializable state storing `math/rand/v2.PCG` state, per-player guesses, `forfeited`, solve duration, `targetWord`)
  * `view.go` (own board with letters + colors; opponent miniature boards with colors ONLY, never letters; `target_word` omitted until player finishes in MP / run ends in Solo / match ends for spectators and forfeited players)
  * `plugin.go` (`New(ds)`, `Meta`, `ConfigSchema`, `ValidateConfig`, `NewMatch` supporting `SeenIDs`/daily sorted `answers.txt`, `HandleAction` with private `invalid_word`, `OnTick`, `NextTickAt`, `OnPlayerDisconnect`/`OnPlayerReconnect`, `MatchResult` with `(7 - guesses_used) * 100` scoring and exact unsolved tie-breaks, `UsedIDs`, `MergeExtraStats` returning `existing`, `MarshalState`/`UnmarshalState`)
* `internal/games/krillion/`:
  * `config.go` (`preview_seconds` default `3` `0..5`, `round_seconds` default `25` `15..60`; ignored in `ModeDaily`)
  * `normalize.go` (NFKC -> NFD strip `unicode.Mn` -> lowercase -> strip `'` and right single quote -> non-alnum to space -> collapse/trim -> strip single leading `the`/`a`/`an` if remainder non-empty)
  * `matcher.go` (`Levenshtein`, `MatchAnswer`; rune length thresholds on candidate string: `< 6` exact, `6..10` dist `<= 1`, `>= 11` dist `<= 2`; `deep_cut` and `krillion` exact only; tie-break: exact > shortest dist > lowest tier points > lexicographically smallest `canonical_id`)
  * `state.go` (serializable state with PCG state, 7 prompts, preview/active/reveal phases, per-player attempt count, `last_attempt_at`, lock-in, `forfeited`)
  * `view.go` (strict zero-answer-disclosure structs: never contains `canonical_id`, `canonical`, `aliases`, answer pools, or other players' raw strings; during active phase hides tier/points/depth/collision/updated total score even from the locked-in player; reveals tier name, post-collision points/depth, collision boolean only in `reveal`/end; echoes viewer's own raw input solely to themselves)
  * `plugin.go` (`New(ds)`, daily prompts sorted by `id` ascending before seeding, `SeenIDs`/`UsedIDs` for solo replay, preview rejection without attempt/cooldown, raw UTF-8 `> 120` byte rejection without attempt, `750ms` cooldown returning private `rate_limited`, `8`-attempt cap locking as `Miss`, immediate advance to `reveal` when all active players lock/exhaust, `4s` reveal pause / solo `next_round`, 50% collision penalty rounded down on points, Solo/Daily win iff `score >= 350`, MP win iff `rank == 1 && score > 0`, `MergeExtraStats` returning `existing`, snapshot determinism)
* Tests: `tests/unit/games/wordle/eval_test.go`, `tests/unit/games/wordle/plugin_test.go`, `tests/unit/games/krillion/normalize_test.go`, `tests/unit/games/krillion/matcher_test.go`, `tests/unit/games/krillion/plugin_test.go`.

### Acceptance Criteria

* Wordle duplicate-letter evaluation matches canonical two-pass rules; opponent views never contain letters; unrevealed `target_word` never leaks.
* Krillion normalization, fuzzy guards, protected niche tiers, tie-breaking, cooldown, attempt cap, preview guard, byte cap, and 50% floor collision penalty all pass deterministically.
* Krillion `ViewForPlayer`, `RoomEvent`, `MatchResult.Summary`, and `PlayerResult.Stats` contain zero valid answer pools, canonical IDs, or other players' strings in any phase.
* `MarshalState` / `UnmarshalState` preserves exact PRNG determinism and overdue timer handling.

---

## m5: Word Bomb, Higher/Lower plugins, and registry

Implement the `wordbomb` and `higherlower` backend plugins and register all four launch games in `internal/games/register.go`.

### Deliverables

* `internal/games/wordbomb/`:
  * `config.go` (`lives` default `3` `1..3`, `initial_fuse_ms` default `10000` `6000..15000`, `difficulty` `easy|normal|hard`, `alphabet_mode` `21|26`)
  * `index.go` (`BuildFragmentIndex` read-only 2- and 3-letter substring index, `PickFragment` with `minCandidates -> 5 -> 1 -> exhausted` fallback)
  * `state.go` (serializable state with PCG state, turn order, `turn_index`, active fragment, fuse deadline, burned word set, per-player lives, letter checklist, accepted words, `current_word_streak`, `best_word_streak`, elimination order, `forfeited`, typing throttle timestamp)
  * `view.go` (active turn, fragment, fuse deadline, lives, checklist, burned/recent accepted words, elimination state)
  * `plugin.go` (`New(ds)`, `SupportsDaily: false`, `SoloHasWinCondition: false`, fuse decay `max(3500, initial_fuse_ms - turn_index * 250)`, `typing` action capped at 64 ASCII chars throttled ~10 Hz returning `SkipCheckpoint: true` without mutating durable state, `submit_word` accepting exact fragment only if valid unused word, bonus life checklist reset even at max lives `3`, dictionary exhaustion ending match with tied rank-1 survivors, `MergeExtraStats` updating `extra.best_word_streak = max(...)`, snapshot determinism)
* `internal/games/higherlower/`:
  * `config.go` (`deck_id` `"mixed"` or specific deck ID, `mp_mode` `"showdown"|"elimination"`, `round_ms` default `10000` `5000..20000`)
  * `state.go` (serializable state with PCG state, deck cursors/reshuffle state excluding immediately preceding item(s), current pair `(A, B)`, phase `playing|reveal|finished`, round index, per-player picks/elapsed/score/eliminated/`rounds_survived`/`forfeited`)
  * `view.go` (hides Item B numeric `value` during `playing`; reveals in `reveal`/end; hides unrevealed opponent picks until reveal)
  * `plugin.go` (`New(ds)`, `SupportsDaily: false`, `SoloHasWinCondition: false`, mandatory same-deck pairing in `Mixed`, single-deck Solo Endless chains `B -> A`, independent pairs in Mixed/Showdown/Elimination, exact ties count as correct, `elapsed_ms > round_ms` rejected as timeout `0` pts, speed formula `100 + floor(50 * max(0, round_ms - elapsed_ms) / round_ms)`, Showdown 10 rounds + tie-breaks, Elimination sudden-death when all miss + `rounds_survived` & `score` scaling, `3s` MP / `1.5s` Solo reveal + `next_round`, `MergeExtraStats` returning `existing`, snapshot determinism)
* `internal/games/register.go` (`RegisterAll(reg, bundle)` registering `wordle`, `krillion`, `wordbomb`, `higherlower`).
* Tests: `tests/unit/games/wordbomb/index_test.go`, `tests/unit/games/wordbomb/plugin_test.go`, `tests/unit/games/higherlower/plugin_test.go`.

### Acceptance Criteria

* Word Bomb `typing` emits `SkipCheckpoint: true` without mutating durable state; fuse decay, burned words, checklist reset at max lives, exhaustion tie, and `MergeExtraStats` pass deterministically.
* Higher/Lower never compares across different decks, hides Item B value until reveal, accepts exact ties, rejects late picks past `round_ms`, and handles simultaneous Elimination misses cleanly.
* `games.RegisterAll` registers all 4 launch games cleanly; `imports_test.go` stays green.

---

## m6: Stats persistence, room actors, and recovery

Implement game-agnostic PostgreSQL stats/daily reservation transactions and the single-writer room/solo actor runtime with host migration, kick cooldowns, disconnect grace rules, solo/daily exemptions, session scoreboards, and restart recovery.

### Deliverables

* `internal/stats/store.go` and `internal/stats/service.go`:
  * `ReserveDaily` (atomic insert of `matches` + `daily_completions ... ON CONFLICT DO NOTHING`, returning existing match ID and status on conflict)
  * `AbandonDailyIfMissing` (atomic update of both `daily_completions` and `matches` from `in_progress` to `abandoned`)
  * `FinishMatch` (idempotent on `current_match_id`, `SELECT id FROM users WHERE id = ANY($1) FOR KEY SHARE` deleted-user guard rolling back cleanly if zero survivors, `match_players` inserts, `daily_completions` completion, `user_game_stats` upsert honoring `MatchResult.HasWinCondition`, `Plugin.MergeExtraStats`, and locked UTC `play_date` daily streak rules including out-of-order late finish protection)
  * `GetUserStats` / `GetMe` (limit default `20` max `50`, today's UTC daily status, never selects `seed`)
  * `GetLeaderboard` (raw `best_score DESC, wins DESC, best_streak DESC`, never selects `seed`)
* `internal/room/code.go` (4-char unambiguous 31-char alphabet via `crypto/rand` rejection sampling)
* `internal/room/scoreboard.go` (`ComputeSessionDeltas`: `max(0, activeCount - rank + 1) + winBonus`)
* `internal/room/types.go` (`ActionQueueCap = 256`, `MaxRoomOccupancy = 16`, `MaxHostedRooms = 5`, `MaxSoloSessions = 5`, `KickCooldown = 5m`, commands, `RoomSnapshot`, `PlayerSnapshot`)
* `internal/room/actor.go` (single goroutine, priority draining of unbounded FIFO `controlQueue` before tick timer and bounded `actionCh`, non-blocking `actor_overloaded` drop, `SkipCheckpoint` ephemeral envelope publishing without mutating state or durable `seq`, checkpoint-before-commit on Redis failure emitting `redis_unavailable`, multiplayer grace + all-disconnected abandon timer, solo/daily grace exemption, host migration across `lobby`/`playing`/`postmatch` with fallback during `playing`, `lobby.leave` semantics per mode, `lobby.kick` immediate forfeit + 5m block, `lobby.start` player-count checks & solo replay carrying `SeenIDs` & daily postmatch reject, shared `match.finished` envelope with internal `PersonalStreaks`)
* `internal/room/solo.go` (atomic Redis-first daily reservation flow handling `503` vs `409` vs `200 resumed` vs `201 created`, solo replay seed/ID regeneration)
* `internal/room/recovery.go` (`SCAN`-based recovery resetting multiplayer `connected` seats to `reconnecting` with `disconnected_at = now` and `tab_count = 0`, exempting solo/daily from grace forfeit, looping `OnTick` for overdue timers, rebuilding per-user room/session caps, discarding corrupt snapshots)
* `internal/room/manager.go` (`CreateRoom` with `SET NX` up to 10 retries, `GetRoomPreview`, `JoinRoom`, `GetRoomActor`, `StartOrResumeSolo`, `JoinSolo`, `GetSoloActor`, `HandleUserDeleted`, `Recover`, `Shutdown` snapshotting all actors and draining in-flight DB writes)
* Tests: `tests/unit/room/code_test.go`, `tests/unit/room/scoreboard_test.go`, `tests/integration/stats/persistence_test.go`, `tests/integration/room/lifecycle_test.go`, `tests/integration/room/recovery_test.go`.

### Acceptance Criteria

* `FinishMatch` is idempotent across retries, safe against concurrent `spiel user delete`, never branches on game slug, and protects `daily_streak` against out-of-order late finishes across UTC midnight.
* `ReserveDaily` handles Redis write failure (`503`, zero DB rows), conflict with `finished`/`abandoned` (`409`), conflict with live Redis keys (`200 resumed`), Redis check error (`503`, does not abandon), and missing Redis keys (`409 daily_abandoned` + atomic abandon).
* Actor handles `actionCh` overload without dropping control signals, `SkipCheckpoint` without incrementing durable `seq`, grace expiry forfeit vs in-grace reconnect, post-forfeit spectator view, host migration in all states, kick immediate forfeit + cooldown, deleted-user cleanup, solo/daily leave & grace exemptions, and restart recovery.
* `imports_test.go` stays green.

---

## m7: WebSocket hub, HTTP API server, and serve CLI

Implement the RFC 6455 WebSocket transport with strict Origin validation and subscribe-before-snapshot ordering, the full HTTP REST API with CSRF/auth/security-header middleware, and `spiel serve` with graceful shutdown.

### Deliverables

* `internal/ws/protocol.go` (`MaxFrameBytes = 16 KiB` -> `1009`, `MaxMsgsPerSecond = 20`, `KeepaliveInterval = 25s`, `MaxTabsPerUserScope = 3`, `CloseSessionRevoked = 4001`, `CloseKicked = 4003`, message constants and envelopes).
* `internal/ws/origin.go` (`ValidateOrigin` rejecting missing/empty/`null` origins and matching case-insensitive scheme, hostname, and effective port against `SPIEL_BASE_URL`).
* `internal/ws/client.go` (read/write loops, frame cap, per-connection token bucket `20 msgs/sec`, `25s` keepalive pings, sliding TTL refresh on `ping`, client `type` routing).
* `internal/ws/hub.go` (thread-safe tracking by `sessionHash`, `userID`, and `scopeKey`; enforces 3-tab cap; `CloseAll(1001)`, `DisconnectSession`, `DisconnectUser`, `KickUserFromScope`, `ActiveSessions`; `DeliverEnvelope` enforcing `TargetUserID` filtering and stripping `PersonalStreaks` while injecting `updated_personal_streak` per player on `match.finished`).
* `internal/ws/handler.go` (validates session `401`, origin `403`, mutually exclusive `room`/`solo` `400`, uppercase room normalization, solo ownership `403`/`404`, tab cap `429`, kick block `403`, room full `409`; subscribes to Redis Pub/Sub **before** reading snapshot, buffers envelopes, upgrades WS, sends `room.snapshot` and optional `game.state`, flushes `ephemeral == true || seq > snapshot_seq`, then streams live).
* `internal/api/response.go`, `internal/api/middleware.go` (`SecurityHeaders` with exact derived `ws://`/`wss://` CSP `connect-src`, `RequireCSRF` requiring `X-Requested-With: spiel` on mutating `/api/*`, `RequireAuth`, `AccessLog` redacting secrets/seeds/Krillion payloads), `internal/api/auth_handlers.go`, `internal/api/games_handlers.go`, `internal/api/health_handlers.go`, `internal/api/room_handlers.go`, `internal/api/solo_handlers.go`, `internal/api/stats_handlers.go`, `internal/api/static_handlers.go` (no SPA fallback for `/api/*` or `/ws`; strict plugin slug validation for `/games/{slug}/game.js` and `/games/{slug}/theme.css`), `internal/api/server.go`.
* Minimal compiling `web/embed.go` (`//go:embed index.html`) and `web/index.html` stub (expanded with full UI shell in `m8` and game plugins in `m9`).
* `internal/cli/serve.go` executing exact boot order from `architecture.md` Section 7.2 and graceful `SIGINT`/`SIGTERM` shutdown (stop accepting -> snapshot all actors -> close WS `1001` -> wait in-flight DB writes -> drain pools). Wire `serve` subcommand in `internal/cli/cli.go`.
* Tests: `tests/unit/ws/origin_test.go`, `tests/unit/api/middleware_test.go`, `tests/e2e/api/security_test.go`.

### Acceptance Criteria

* Unauthenticated protected `/api/*` and `/ws` return `401`; missing/wrong `X-Requested-With` on mutating `/api/*` returns `403`; bad/missing/`null` WS Origin returns `403`; passing both/neither `room` and `solo` returns `400`; non-owner `GET /ws?solo={id}` returns `403`.
* `TargetUserID` filtering and `updated_personal_streak` injection never leak across users or spectators.
* Subscribe-before-snapshot delivers durable events strictly after `snapshot_seq` without gaps or duplicate durable replays.
* Full login rate limiting, `passwd`/`delete`/logout live WS close (`4001`), 3-tab cap, frame cap (`1009`), and unknown `/api/*` JSON `404` pass E2E.
* `CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel` builds a standalone server binary.

---

## m8: Embedded platform shell UI and hub components

Build the zero-bundler vanilla ES module web shell, dark editorial obsidian theme (`#0B0D12`), WebSocket client, Web Audio cue synthesizer, History router, dynamic game host loader, and all lobby/hub/stats/leaderboard components.

### Deliverables

* `web/embed.go` updated to embed `index.html`, `favicon.svg`, `css/*`, `js/*`, `js/components/*`.
* `web/index.html` (semantic HTML5, mobile viewport, zero inline scripts/styles) and `web/favicon.svg`.
* `web/css/tokens.css`, `web/css/base.css` (`100dvh`, `>= 44px` tap targets, `tabular-nums`, `prefers-reduced-motion` resets), `web/css/hub.css`, `web/css/lobby.css`.
* `web/js/dom.js` (`el`, `clear`, `setText` -- strictly no `innerHTML`/`outerHTML`/`insertAdjacentHTML`/`document.write`, no inline `style` attributes), `web/js/api.js` (always sends `X-Requested-With: spiel`), `web/js/ws.js` (`SpielSocket` with `seq` tracking, `ping`/clock-offset sync, exponential backoff reconnect), `web/js/audio.js` (Web Audio API synth + persistent mute toggle), `web/js/game_host.js` (dynamic `/games/<slug>/game.js` + `theme.css` loader setting `data-game="<slug>"` and managing `update`/`event`/`unmount`), `web/js/router.js`, `web/js/store.js`, `web/js/main.js`.
* `web/js/components/login.js`, `hub.js`, `lobby.js`, `config_form.js` (schema-driven form rendering `int`/`bool`/`select`), `scoreboard.js` (bottom-sheet drawer on mobile), `stats.js`, `leaderboard.js`, `toast.js`.
* Static security audit test: `tests/unit/web/security_test.go` scanning all files under `web/` for forbidden DOM sinks, inline `<script>`, inline `style="..."`, `<style>` tags, external asset fetches, `100dvh`, and `prefers-reduced-motion`.

### Acceptance Criteria

* All platform shell views render cleanly via safe DOM helpers with zero inline styles or scripts.
* `tests/unit/web/security_test.go` passes with zero violations.
* `CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel` embeds all shell assets cleanly.

---

## m9: Per-game frontend plugins and bespoke themes

Implement all four self-contained frontend game plugins and bespoke atmospheric CSS themes under `web/games/<slug>/`, updating `web/embed.go` and verifying static serving and XSS/CSP hygiene.

### Deliverables

* `web/embed.go` updated to include `games/*`.
* `web/games/wordle/game.js` & `web/games/wordle/theme.css` (Ink & Press: deep slate / warm linen toggle, colorblind palette toggle, 3D `rotateX` staggered tile flips, built-in touch keyboard suppressing OS keyboard on mobile, miniature color-only opponent boards, `prefers-reduced-motion`).
* `web/games/krillion/game.js` & `web/games/krillion/theme.css` (Abyssal Descent: pelagic depth background transitions via CSS classes/data attributes, sonar countdown ring via SVG attributes, vertical `0 m -> 7,000 m` depth gauge, bioluminescent tier badges, autofocused native input, never renders any unrevealed or other-player answers, `prefers-reduced-motion`).
* `web/games/wordbomb/game.js` & `web/games/wordbomb/theme.css` (Arcade Pyrotechnics: `#110F15` canvas, pulsing syllable core, SVG fuse ring shifting amber -> crimson with heartbeat below 3s, live keystroke mirror strip, 21/26-letter bonus progress ribbon, `prefers-reduced-motion`).
* `web/games/higherlower/game.js` & `web/games/higherlower/theme.css` (Editorial Split-Stage: stacked mobile / 50-50 desktop duotone duel cards, `VS` badge morphing to check/cross on reveal, rolling odometer numerals on reveal, arrow-key shortcuts, `prefers-reduced-motion`).
* Extend `tests/unit/web/security_test.go` to verify all 4 game plugins are embedded in `web.FS`, export `default` with matching `slug`/`themeClass`/`mount`, honor `prefers-reduced-motion`, and pass full XSS/CSP checks.
* Extend `tests/unit/api/middleware_test.go` (or static handler subtests) to verify `/games/<slug>/game.js` and `/games/<slug>/theme.css` return `200` with `web.FS` for all 4 registered slugs and `404` for unknown/traversal slugs.

### Acceptance Criteria

* All 4 frontend plugins load dynamically via `game_host.js` contract (`slug`, `themeClass`, `mount` -> `{ update, event, unmount }`).
* Zero unsafe DOM sinks, inline styles, inline scripts, or external asset fetches across the entire `web/` tree.
* Every theme respects `prefers-reduced-motion` and uses `>= 44px` touch targets and `100dvh`-compatible layouts.

---

## m10: Full-stack E2E game verification and UI guide

Complete end-to-end verification of all four launch games over real HTTP, WebSocket, PostgreSQL, and Redis stacks, proving every item in `spec.md` Section 12 V1 Verification Checklist, plus document the optional Playwright mobile/desktop viewport smoke checks.

### Deliverables

* `tests/e2e/games/krillion_zero_leak_test.go` (solo, daily, and multiplayer runs inspecting every HTTP response, every WS frame, PostgreSQL `matches` row, `matches.metadata`, `match_players.stats`, `/api/stats/me`, `/api/leaderboard/krillion`, and captured `slog` output to assert zero answer pools, zero canonical names/IDs, zero other-player raw inputs, and zero `seed` leakage; verifies collision penalty, anti-probing, and daily lock/resume).
* `tests/e2e/games/wordle_race_test.go` (multiplayer race proving opponent WS payloads contain only tile colors never letters, unrevealed target word stays hidden, finished player sees target while active opponent does not, exact scoring, solo replay non-repetition via `SeenIDs`, and daily lock).
* `tests/e2e/games/wordbomb_match_test.go` (multiplayer turn order, live `typing` ephemeral delivery without incrementing durable `seq`, burned words, fuse timeout life deduction, checklist bonus life + reset at max lives, Solo Survival endless `HasWinCondition == false` + `extra.best_word_streak`).
* `tests/e2e/games/higherlower_match_test.go` (Showdown 10 rounds + speed scoring + Item B value hidden until reveal, Elimination sudden-death when all miss, Mixed same-deck pairing, Solo Endless chaining + `HasWinCondition == false`).
* `tests/e2e/ui/README.md` (manual and optional Playwright smoke-check checklist covering `375x667` mobile with soft keyboard open and `1440x900` desktop across login, hub, lobby, all 4 games, stats, leaderboard, and colorblind/reduced-motion modes).

### Acceptance Criteria

* Every item in `spec.md` Section 12 V1 Verification Checklist is verified by passing automated tests or documented in `tests/e2e/ui/README.md` for visual browser checks.
* `CGO_ENABLED=0 go build -o /tmp/spiel ./cmd/spiel`, `go vet -tags="integration e2e" ./...`, and `go test -race -tags="integration e2e" ./...` all pass cleanly (and with `SPIEL_TEST_REQUIRE_SERVICES=1` when PostgreSQL 17 and Redis 7 are running).
