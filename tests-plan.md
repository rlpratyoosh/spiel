# Spiel: Test Plan

**Stage:** `planning`
**Sources of Truth:** [spec.md](file:///home/sp/battlestation/spiel/spec.md), [architecture.md](file:///home/sp/battlestation/spiel/architecture.md), [plan.md](file:///home/sp/battlestation/spiel/plan.md)

## Test Harness Prerequisites (from m0)

Milestone `m0` establishes the Go `testing` framework, build-tag tiers (`unit` default, `integration`, `e2e`), `compose.yml` (PostgreSQL 17 + Redis 7 with `noeviction`), `tests/testdata/` fixtures, `tests/testutil/` helpers (`FakeClock`, `DummyPlugin`, `DialTestWS`, and skeletons wired in `m1`/`m3`), `tests/unit/m0_smoke_test.go`, and `tests/unit/arch/imports_test.go`.

* **No services required:** `go test -race ./...`
* **Integration:** `go test -race -tags=integration ./tests/integration/...`
* **End-to-End:** `go test -race -tags=e2e ./tests/e2e/...`
* **CI strict (fails instead of skipping if Postgres/Redis unreachable):** `SPIEL_TEST_REQUIRE_SERVICES=1 go test -race -tags="integration e2e" ./...`

Every section below maps 1-to-1 and in exact order to `m1..m10` in [plan.md](file:///home/sp/battlestation/spiel/plan.md) and [milestones.json](file:///home/sp/battlestation/spiel/milestones.json).

---

## m1: Core config, error codes, PostgreSQL, and Redis stores

**Command:** `go test -race -tags=integration ./tests/unit/config/... ./tests/unit/arch/... ./tests/integration/db/... ./tests/integration/redis/...`

* **`tests/unit/config/config_test.go`**
  * `TestConfig_LoadServeDefaults`: default addr, pool cap, durations, secure cookies, header.
  * `TestConfig_ValidateServe`: rejects missing `SPIEL_DATABASE_URL`, missing `SPIEL_REDIS_URL`, `SPIEL_DAILY_SALT` shorter than 32 UTF-8 bytes, `SPIEL_DB_MAX_CONNS` outside `2..25`, zero/negative durations, and `SPIEL_BASE_URL` with path, query, fragment, userinfo, or non-http(s) scheme.
  * `TestConfig_HTTPSInsecureCookieWarning`: logs `WARN` when `SPIEL_BASE_URL` is `https://` and `SPIEL_SECURE_COOKIES=false`.
  * `TestConfig_EffectivePort`: returns `"80"` for `http`, `"443"` for `https`, explicit port otherwise.
  * `TestConfig_ExtractClientIP`: ignores `SPIEL_REAL_IP_HEADER` when `SPIEL_TRUST_PROXY=false`; parses trimmed single IP when `true`; warns and falls back to socket `RemoteAddr` on comma-separated multi-value headers or malformed values.
* **`tests/integration/db/migrate_test.go`** (`//go:build integration`)
  * `TestMigrate_Idempotent`: runs `db.Migrate` twice on a fresh database/schema and verifies all 7 tables and indexes exist with matching `schema_migrations` version.
  * `TestMigrate_ConstraintsAndCascades`: enforces `users.username` regex, `users.display_name` length `1..64`, `users.role` enum, `matches.mode`/`status` enums, `daily_completions.status` enum, and `ON DELETE CASCADE` from `users` to `sessions`, `match_players`, `user_game_stats`, `daily_completions`.
* **`tests/integration/redis/store_test.go`** (`//go:build integration`)
  * `TestRoomStore_TryCreateAndCheckpoint`: verifies `SET NX` uniqueness, TTL assignment, `LoadRoom`/`LoadPlayers`/`LoadMatchState`, kick set/delete, `RefreshTTL`, `DeleteRoom`, and `ScanRoomCodes` discovery.
  * `TestSoloStore_ExistsBoth`: verifies `(true, nil)` when both meta and match keys exist, `(false, nil)` when either key is missing, and `(false, err)` wrapped with `CodeRedisUnavailable` when Redis connection is closed.
  * `TestPubSub_EnvelopeAndRevocation`: verifies round-trip delivery on room/solo event channels and `spiel:auth:revocations`.
* **`tests/unit/arch/imports_test.go`**
  * Re-runs AST audit confirming `internal/apperr`, `internal/config`, `internal/db`, and `internal/redisstore` never import `internal/games/*`.

---

## m2: Authentication, rate limiting, revocations, and CLI

**Command:** `go test -race -tags="integration e2e" ./tests/unit/auth/... ./tests/integration/auth/... ./tests/e2e/cli/...`

* **`tests/unit/auth/avatar_test.go`**
  * `TestAvatarColorForUsername_Deterministic`: same username always yields same palette hex; output belongs to approved accessible palette.
* **`tests/unit/auth/password_test.go`**
  * `TestPasswordHasher_LengthBounds`: enforces `8..128` UTF-8 bytes on `ValidatePasswordLength` and `Hash`.
  * `TestPasswordHasher_VerifyRoundTrip`: accepts correct password, rejects wrong password, rejects `> 128` byte login password immediately without running Argon2id.
  * `TestPasswordHasher_VerifyDummy`: executes constant-time dummy Argon2id check cleanly.
  * `TestPasswordHasher_SemaphoreSaturation`: holding 2 concurrent Argon2id slots causes a 3rd caller to fail fast after `250ms` with `apperr.CodeAuthBusy` and `RetryAfter == 1`.
* **`tests/unit/auth/ratelimit_test.go`**
  * `TestIPRateLimiter_BurstAndRefill`: allows burst `10`, blocks 11th with `retryAfter > 0`, refills at `10/min` using fake `time.Time` and evicts idle entries past `15m`.
  * `TestIPRateLimiter_IdleEvictionAndLRU`: evicts entries idle past `10m` and drops least-recently-seen entry when `maxEntries` is reached with no idle entries.
* **`tests/integration/auth/revocation_test.go`** (`//go:build integration`)
  * `TestAuthService_LoginLogoutAndDummyHash`: verifies valid login sets session hash in DB, unknown user runs dummy check and returns `invalid_credentials`, logout deletes session row.
  * `TestAuthService_SetPasswordRevokesAndPublishes`: deletes all DB sessions for the user and publishes `{ user_id, reason: "passwd" }` on `spiel:auth:revocations`.
  * `TestAuthService_DeleteUserCascadesAndPublishes`: cascades DB rows and publishes `{ user_id, reason: "delete" }`.
  * `TestRevalidator_PubSubAndPoll`: verifies both Pub/Sub revocation and periodic DB revalidation invoke `DisconnectUser` / `DisconnectSession` / `HandleUserDeleted` as appropriate.
* **`tests/e2e/cli/cli_test.go`** (`//go:build e2e`)
  * `TestCLI_UserNonTTYFailsFast`: compiled `spiel` binary exits non-zero on `spiel user add` and `spiel user passwd` when stdin is a pipe rather than a TTY.
  * `TestCLI_UserListAndDelete`: exercises `user list` and `user delete` against test PostgreSQL (and Redis when configured) cleanly.

---

## m3: Static datasets, loaders, and startup validation

**Command:** `go test -race ./tests/unit/dataset/...`

* **`tests/unit/dataset/loader_test.go`**
  * `TestLoadAll_EmbeddedBundle`: loads real `data.FS` and asserts Wordle `len(Answers) >= 365`, `len(ValidGuesses) >= len(Answers)`, `Answers` sorted ascending; Krillion `len(Prompts) >= 7`, `Prompts` sorted by `ID` ascending, zero duplicate normalized strings across distinct `canonical_id`s; Word Bomb `len(Words) >= 10000`; Higher/Lower `len(Decks) >= 1`, each deck `>= 20` items with finite numeric values.
  * `TestLoadAll_TestdataFixtures`: loads `tests/testdata/` via `testutil.LoadTestBundle`.
  * `TestLoadAll_InvalidFixtures`: verifies fail-fast errors on `krillion_dup_norm.json`, `krillion_bad_tier.json`, `higherlower_few_items.json`, and `wordle_short.txt`.
  * `TestLoadAll_DataDirNoFallback`: setting `SPIEL_DATA_DIR` to an empty or invalid temp directory returns an error without falling back to embedded `data.FS`.
  * `TestLoadAll_HigherLowerNonFinite`: rejects `NaN`/`Inf` or duplicate item IDs inside a deck.

---

## m4: Wordle and Krillion game plugins

**Command:** `go test -race ./tests/unit/games/wordle/... ./tests/unit/games/krillion/...`

* **`tests/unit/games/wordle/eval_test.go`**
  * `TestEvaluateGuess_DuplicateLetters`: verifies canonical two-pass rules including `SPEED` vs `ABIDE`, `SPEED` vs `CREEP`, `EERIE` vs `CREEP`, `ALLOY` vs `LLAMA`, exact match (all green), and zero overlap (all gray).
* **`tests/unit/games/wordle/plugin_test.go`**
  * `TestWordle_InvalidGuessNoConsume`: wrong length, non-ASCII, and non-dictionary guesses emit private `invalid_word` (`TargetUserID == &playerID`) and leave guess count unchanged.
  * `TestWordle_RevealBoundaryAndOpponentBoards`: active viewer and spectator (`uuid.Nil`) never receive `target_word`; opponent boards contain tile colors only (never guessed letters); finished MP player sees `target_word` while active opponent does not; match end reveals to everyone; forfeited player sees spectator view until match end.
  * `TestWordle_DailyDeterminismAndSoloReplay`: daily seed selects identical word from sorted `answers.txt`; solo unlimited honors `SeenIDs` and reshuffles after exhaustion.
  * `TestWordle_ScoringAndTieBreaks`: verifies `(7 - guesses_used) * 100`, `0` on failure/timeout, speed tie-break, distinct green union tie-break, distinct green+yellow union tie-break, and exact ties.
  * `TestWordle_SnapshotDeterminism`: `MarshalState`/`UnmarshalState` round-trip preserves identical future behavior and timer deadlines.
* **`tests/unit/games/krillion/normalize_test.go`**
  * `TestNormalize_UnicodeAndArticles`: verifies NFKC + NFD combining-mark stripping (e.g., `e` + combining acute vs precomposed), lowercase, apostrophe removal (`'` and right single quote), punctuation replacement, whitespace collapse/trim, leading `the`/`a`/`an` stripping, and keeping `"the"` when stripping would empty the string.
* **`tests/unit/games/krillion/matcher_test.go`**
  * `TestMatchAnswer_FuzzyThresholdsOnCandidate`: `< 6` rune candidate rejects distance `1` even for longer input; `6..10` runes allows distance `<= 1`; `>= 11` runes allows distance `<= 2`.
  * `TestMatchAnswer_ProtectedNicheTiers`: `deep_cut` and `krillion` reject Levenshtein distance `1` and accept only exact normalized canonical/alias matches.
  * `TestMatchAnswer_DeterministicTieBreak`: exact beats fuzzy, shortest distance wins, lowest tier points wins (never elevates tier), lexicographically smallest `canonical_id` breaks remaining ties.
* **`tests/unit/games/krillion/plugin_test.go`**
  * `TestKrillion_ZeroAnswerDisclosure`: inspects JSON from `ViewForPlayer` (active, locked-in, reveal, finished, spectator), `RoomEvent`, `MatchResult.Summary`, and `PlayerResult.Stats`; asserts zero canonical names, zero aliases, zero canonical IDs, zero answer pools, and zero other players' raw strings appear anywhere.
  * `TestKrillion_PreviewAndAntiProbing`: preview rejects submission with private `invalid_answer` without consuming attempt or starting `750ms` cooldown; `> 120` UTF-8 bytes rejected without consuming attempt; `< 750ms` returns private `rate_limited`; `8` invalid attempts lock as `Miss`; locked-in player sees only `{ locked: true }` + own raw string until `reveal`.
  * `TestKrillion_CollisionPenaltyAndDailyConfig`: two players submitting different aliases of the same `canonical_id` incur 50% floor penalty on points (`15 -> 7`, `85 -> 42`, `10 -> 5`) and `collision: true`; `ModeDaily` ignores client config and sorts prompts by `id` ascending before seeding; solo/daily win iff `score >= 350`.
  * `TestKrillion_SnapshotAndEarlyAdvance`: advances immediately to `reveal` when all active players lock/exhaust; `next_round` works in solo reveal only; `MarshalState`/`UnmarshalState` round-trip preserves exact PRNG and deadlines.

---

## m5: Word Bomb, Higher/Lower plugins, and registry

**Command:** `go test -race ./tests/unit/games/wordbomb/... ./tests/unit/games/higherlower/... ./tests/unit/arch/...`

* **`tests/unit/games/wordbomb/index_test.go`**
  * `TestFragmentIndex_PickFragmentFallback`: selects fragment meeting `minCandidates`, falls back cleanly to `>= 5`, then `>= 1`, then `("", false)` when exhausted.
* **`tests/unit/games/wordbomb/plugin_test.go`**
  * `TestWordBomb_FuseDecayAndBurnedWords`: verifies `max(3500, initial_fuse_ms - turn_index * 250)`, rejects reused words (including words used by eliminated players), accepts exact fragment only when it is a valid unused dictionary word.
  * `TestWordBomb_TypingSkipCheckpoint`: caps draft at 64 ASCII chars, throttles ~10 Hz, returns `SkipCheckpoint: true`, and leaves durable state completely unchanged.
  * `TestWordBomb_BonusChecklistAndExhaustion`: clearing 21- or 26-letter checklist grants `+1` life capped at `3` and resets checklist even when already at max lives; dictionary exhaustion ends match with all survivors tied at rank `1`.
  * `TestWordBomb_SoloExtraStatsAndSnapshot`: `HasWinCondition == false`, `score == accepted_words`, `MergeExtraStats` keeps `max(existing, best_word_streak)`, `MarshalState`/`UnmarshalState` preserves determinism and turn order.
* **`tests/unit/games/higherlower/plugin_test.go`**
  * `TestHigherLower_SameDeckAndChaining`: `Mixed` never pairs across different decks; single-deck Solo Endless chains `B -> A`; Mixed/Showdown/Elimination draw independent same-deck pairs; deck exhaustion reshuffles excluding immediately preceding item(s).
  * `TestHigherLower_ItemBHiddenAndExactTie`: Item B numeric `value` is omitted from `ViewForPlayer` during `playing` and shown in `reveal`; exact ties count as correct.
  * `TestHigherLower_ShowdownAndElimination`: `elapsed_ms > round_ms` rejected as timeout (`0` pts); Showdown scores `100 + floor(50 * max(0, round_ms - elapsed_ms) / round_ms)` across 10 rounds; Elimination survives all remaining players on simultaneous final-round miss and scores `correct_picks * 100 + cumulative_speed_bonus`; Solo Endless sets `HasWinCondition == false`.
  * `TestHigherLower_SnapshotDeterminism`: `MarshalState`/`UnmarshalState` round-trip preserves exact PRNG and deadlines.
* **`tests/unit/arch/imports_test.go`**
  * Confirms zero cross-plugin imports between `wordle`, `krillion`, `wordbomb`, and `higherlower`, and zero core package imports of `internal/games/*`.

---

## m6: Stats persistence, room actors, and recovery

**Command:** `go test -race -tags=integration ./tests/unit/room/... ./tests/integration/stats/... ./tests/integration/room/... ./tests/unit/arch/...`

* **`tests/unit/room/code_test.go`**
  * `TestGenerateCode_FormatAndAlphabet`: 4 chars strictly from the 31-char unambiguous alphabet (never contains `0`, `O`, `1`, `I`, `L`).
* **`tests/unit/room/scoreboard_test.go`**
  * `TestComputeSessionDeltas_TiesAndSingle`: 4-player standard (`5, 3, 2, 1`), tied rank-1 (`5, 5, 2`), and non-winner cases (`won == false` omits win bonus).
* **`tests/integration/stats/persistence_test.go`** (`//go:build integration`)
  * `TestFinishMatch_IdempotentAndExtraStats`: calling `FinishMatch` twice with the same `MatchID` increments `games_played` and `wins` exactly once; `HasWinCondition == false` leaves `wins`/`current_streak`/`best_streak` unchanged while updating `best_score` and `MergeExtraStats`.
  * `TestFinishMatch_DeletedUserGuard`: excluding a deleted `user_id` via `FOR KEY SHARE` commits surviving players atomically with preserved ranks/scores; zero surviving users rolls back with zero orphaned `matches` rows.
  * `TestFinishMatch_DailyStreakOutOfOrder`: late finish across UTC midnight where `last_daily_date >= play_date` leaves `daily_streak` unchanged; consecutive UTC day increments; gap resets to `1`.
  * `TestReserveDaily_ConflictsAndAbandon`: covers fresh insert, conflict returning existing ID, and `AbandonDailyIfMissing` updating both tables atomically.
  * `TestGetMeAndLeaderboard_NoSeed`: verifies returned JSON/structs never include `seed` and obey `limit` bounds.
* **`tests/integration/room/lifecycle_test.go`** (`//go:build integration`)
  * `TestRoomActor_OverloadAndSkipCheckpoint`: full `actionCh` (256) returns `actor_overloaded` without dropping control signals; `SkipCheckpoint: true` publishes `ephemeral: true` without incrementing durable `seq` or writing Redis.
  * `TestRoomActor_ReconnectGraceAndHostMigration`: in-grace reconnect restores seat without calling `OnPlayerDisconnect`; post-grace expiry calls `OnPlayerDisconnect` once and keeps returning user as spectator; host migrates deterministically by lowest `join_seq` across `lobby`, `playing` (with fallback), and `postmatch`.
  * `TestRoomActor_KickAndDeletedUser`: `lobby.kick` forfeits immediately mid-match and sets `5m` cooldown; `HandleUserDeleted` removes seat, drops `session_scores`, migrates host, and terminates owned solo/daily sessions.
  * `TestRoomActor_AllDisconnectedVsSoloExemption`: all-disconnected MP abandons after grace; `solo` and `daily` remain exempt from grace forfeit and abandon; `lobby.leave` deletes `solo` Redis keys immediately while leaving `daily` resumable.
  * `TestSoloManager_DailyReservationRaces`: Redis down on start returns `503` with zero DB rows; conflict + live Redis returns `200 resumed`; conflict + Redis error returns `503` without abandoning; conflict + missing Redis returns `409 daily_abandoned`; solo replay carries `SeenIDs`, daily rejects `lobby.start` in `postmatch`.
* **`tests/integration/room/recovery_test.go`** (`//go:build integration`)
  * `TestRecover_RestartRehydratesAndResetsSeats`: resets MP `connected` seats to `reconnecting` with `disconnected_at = now` and `tab_count = 0`; exempts solo/daily; loops `OnTick` for overdue timers; rebuilds per-user caps; discards corrupt snapshots cleanly.

---

## m7: WebSocket hub, HTTP API server, and serve CLI

**Command:** `go test -race -tags=e2e ./tests/unit/ws/... ./tests/unit/api/... ./tests/e2e/api/... ./tests/unit/arch/...`

* **`tests/unit/ws/origin_test.go`**
  * `TestValidateOrigin`: accepts exact scheme/host/effective-port match (including implicit `80`/`443` and uppercase host); rejects missing, empty, `"null"`, wrong scheme, wrong host, and wrong port.
* **`tests/unit/api/middleware_test.go`**
  * `TestSecurityHeaders`: verifies `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and exact derived `ws://`/`wss://` CSP `connect-src` (no wildcards).
  * `TestRequireCSRF`: rejects missing or mismatched `X-Requested-With` on `POST`/`PUT`/`PATCH`/`DELETE` with `403 forbidden`; passes `GET` and valid header.
  * `TestStaticHandlers_NoAPIFallbackAndSlugCheck`: unknown `/api/*` returns JSON `404` (never `index.html`); unknown/malformed `/games/<slug>/game.js` returns `404`.
* **`tests/e2e/api/security_test.go`** (`//go:build e2e`)
  * `TestAPI_AuthAndOwnership`: unauthenticated protected `/api/*` and `/ws` return `401`; `/healthz` and `/api/auth/login` are public; `GET /ws?room=A&solo=B` and bare `GET /ws` return `400`; bad/missing/`null` Origin returns `403`; non-owner `GET /ws?solo=<id>` returns `403`; login rate limit returns `429`.
  * `TestWS_SubscribeBeforeSnapshotAndCaps`: verifies durable envelopes arrive strictly after `snapshot_seq` without gaps or duplicate replays; `TargetUserID` filtering and `updated_personal_streak` injection isolate per user; 4th tab returns `429 too_many_connections`; frame `> 16 KiB` closes with `1009`.
  * `TestWS_LiveRevocation`: logout, `passwd`, and `delete` immediately close open WebSockets with `4001 session_revoked`; graceful shutdown closes with `1001`.
* **`tests/unit/arch/imports_test.go`**
  * Confirms only `internal/cli/serve.go` (and test harnesses) imports `internal/games`, and `internal/ws` + `internal/api` have zero forbidden imports or game slug literals.

---

## m8: Embedded platform shell UI and hub components

**Command:** `go test -race ./tests/unit/web/...`

* **`tests/unit/web/security_test.go`**
  * `TestWebSecurity_NoUnsafeDOMSinks`: scans every `.js` and `.html` file in `web/` and fails on `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, or inline `<script>` tags with bodies.
  * `TestWebSecurity_NoInlineStylesOrTags`: scans every `.js` and `.html` file in `web/` and fails on `style="..."`, `setAttribute('style', ...)`, `setAttribute("style", ...)`, or `<style>` tags (enforcing `style-src 'self'`).
  * `TestWebSecurity_NoExternalAssetURLs`: confirms zero `http://`/`https://` `<script>`, `<link>`, `<img src>`, or audio URLs inside `web/` (zero external fetches).
  * `TestWebSecurity_ResponsiveAndMotionCSS`: confirms `100dvh` and `prefers-reduced-motion` are present in core shell CSS.
  * `TestWebEmbed_ShellFilesPresent`: asserts `web.FS` contains `index.html`, `favicon.svg`, all `css/*`, `js/*`, and `js/components/*` files.

---

## m9: Per-game frontend plugins and bespoke themes

**Command:** `go test -race ./tests/unit/web/... ./tests/unit/api/...`

* **`tests/unit/web/security_test.go`** (extended)
* **`tests/unit/web/plugins_test.go`**
  * `TestWebPlugins_AllFourEmbeddedAndValid`: asserts `web.FS` contains `game.js` and `theme.css` for `wordle`, `krillion`, `wordbomb`, and `higherlower`; each `game.js` exports `default` with matching `slug`, `themeClass`, and `mount` function; each `theme.css` includes `prefers-reduced-motion`.
  * `TestWebSecurity_NoUnsafeDOMSinks` / `TestWebSecurity_NoInlineStylesOrTags` / `TestWebSecurity_NoExternalAssetURLs` now cover all 4 `web/games/*/` plugin directories automatically.
* **`tests/unit/api/static_games_test.go`**
  * `TestStaticHandlers_RegisteredGameAssets`: serves `200` for `/games/<slug>/game.js` and `/games/<slug>/theme.css` across all 4 registered plugins using `web.FS`, and `404` for unknown or path-traversal slugs.

---

## m10: Full-stack E2E game verification and UI guide

**Command:** `go test -race -tags="integration e2e" ./tests/e2e/... ./tests/unit/arch/... ./tests/unit/web/...`

* **`tests/e2e/games/krillion_zero_leak_test.go`** (`//go:build e2e`)
  * `TestKrillionE2E_ZeroAnswerLeakAndCollision`: runs solo, daily, and 2-player multiplayer dives; captures every HTTP response, every WebSocket frame, structured `slog` output, PostgreSQL `matches` / `matches.metadata` / `match_players.stats`, `/api/stats/me`, and `/api/leaderboard/krillion`; asserts zero canonical names, zero aliases, zero canonical IDs, zero answer pools, zero other-player raw strings, and zero `seed` values appear anywhere; verifies 50% floor collision penalty on alias collision and daily lock/resume semantics.
* **`tests/e2e/games/wordle_race_test.go`** (`//go:build e2e`)
  * `TestWordleE2E_MultiplayerRaceAndReveal`: 2-player race over WS verifying opponent payloads contain only tile colors (never letters), hidden target stays omitted until player finishes, solo replay avoids repeated words, and daily run persists completion lock + streak.
* **`tests/e2e/games/wordbomb_match_test.go`** (`//go:build e2e`)
  * `TestWordBombE2E_MatchAndSoloSurvival`: multiplayer match verifying turn order, live `typing` frames do not increment durable `seq`, burned words rejected, fuse timeout drops life, checklist bonus life grants/resets; Solo Survival records `best_score` and `extra.best_word_streak` without incrementing `wins`/`current_streak`.
* **`tests/e2e/games/higherlower_match_test.go`** (`//go:build e2e`)
  * `TestHigherLowerE2E_ShowdownEliminationAndSolo`: Showdown 10 rounds hide Item B value until reveal and apply speed bonus; Elimination handles simultaneous final-round miss gracefully; Mixed mode stays same-deck per pair; Solo Endless records chain as `best_score` without incrementing `wins`/`current_streak`.
* **`tests/e2e/ui/README.md`**
  * Documents manual browser smoke verification matrix for `375x667` mobile (soft keyboard open, `100dvh`, `>= 44px` tap targets, Wordle touch keyboard, bottom-sheet drawers) and `1440x900` desktop (live sidebars, arrow keys, `prefers-reduced-motion`).
