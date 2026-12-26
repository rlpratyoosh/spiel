## m1: Core config, error codes, PostgreSQL, and Redis stores

- **Role:** test
- **Summary:** Added upfront m1 unit and integration tests under tests/ covering config loading/validation/IP extraction, AST plugin-isolation checks, PostgreSQL schema migrations/constraints/cascades, and Redis key/error/PubSub contracts. Verified all four packages compile cleanly under go test -race -tags=integration and fail red on the current m0 stubs for config, db, and redis (while arch passes on the clean stubs).
- **Key Files:**
  - `tests/unit/arch/imports_test.go`: AST audit confirming core packages never import internal/games/* and internal/room, internal/ws, internal/api, and internal/stats contain no concrete launch game slug literals.
  - `tests/unit/config/config_test.go`: Black-box unit tests for LoadServeConfig defaults, ValidateServe edge cases, HTTPS insecure cookie warning, EffectivePort, ExtractClientIP proxy handling, and apperr wrapping/status mapping.
  - `tests/integration/db/migrate_test.go`: Build-tagged integration tests for idempotent db.Migrate across isolated schemas, table/index presence, schema_migrations version recording, CHECK constraints, and ON DELETE CASCADE behavior.
  - `tests/integration/redis/store_test.go`: Build-tagged integration tests for redisstore key helpers, IsNotFound, WrapUnavailable error wrapping with CodeRedisUnavailable, and PubSub round-trip delivery on room event and auth revocation channels.
- **Contracts & Decisions:**
  - internal/redisstore/client.go in m0 does not yet declare RoomStore/NewRoomStore or SoloStore/NewSoloStore; tests/integration/redis/store_test.go targets only the stubbed redisstore API surface so it compiles cleanly and fails red on m0 stubs without modifying files outside tests/.
  - Integration tests fail explicitly (not skip) when db.Open, redisstore.Open, or redisstore.Ping return ErrNotImplemented, and only skip on real service unavailability when SPIEL_TEST_REQUIRE_SERVICES is not set to 1.
  - PostgreSQL migration tests isolate each run in a random temporary schema with search_path and clean up via DROP SCHEMA CASCADE in t.Cleanup.
  - Verified command: go test -race -tags=integration ./tests/unit/config/... ./tests/unit/arch/... ./tests/integration/db/... ./tests/integration/redis/... compiled cleanly and exited 1 with FAIL in config, db, and redis against m0 stubs and ok in arch.

## m2: Authentication, rate limiting, revocations, and CLI

- **Role:** test
- **Summary:** Added upfront m2 unit, integration, and e2e tests under tests/ covering avatar color determinism, Argon2id password hashing and semaphore saturation, IP LRU rate limiting, auth session/revocation contracts over PostgreSQL and Redis Pub/Sub, and compiled CLI user commands. Verified all three packages compile cleanly with go test -race -tags="integration e2e" -c and fail red on the current m0 stubs.
- **Key Files:**
  - `tests/unit/auth/avatar_test.go`: Validates internal/auth/avatar.go exports deterministic AvatarColorForUsername(username string) string with accessible hex palette entries and no rand/time imports; provides shared AST parsing helpers for tests/unit/auth.
  - `tests/unit/auth/password_test.go`: Validates internal/auth/password.go declares PasswordHasher, NewPasswordHasher, ValidatePasswordLength, Hash, Verify, and VerifyDummy with Argon2id constants (32 MiB, iterations 3, parallelism 1, salt 16, key 32), password byte bounds (8..128), constant-time comparison, dummyHash defense, and 2-slot / 250ms semaphore returning CodeAuthBusy with Retry-After.
  - `tests/unit/auth/ratelimit_test.go`: Validates internal/auth/ratelimit.go declares IPRateLimiter, NewIPRateLimiter, and concurrency-safe (*IPRateLimiter).Allow(ip netip.Addr, now time.Time) (bool, time.Duration) using the passed clock without time.Now(), with idleTTL eviction and bounded LRU maxEntries tracking.
  - `tests/integration/auth/revocation_test.go`: Build-tagged integration tests for auth session/service/revalidator contracts, PostgreSQL open/migrate readiness, and Redis Pub/Sub round-trip revocation events (passwd and delete) on spiel:auth:revocations.
  - `tests/e2e/cli/cli_test.go`: Build-tagged e2e tests that build ./cmd/spiel into a temp binary, assert spiel user add and spiel user passwd fail fast with a TTY/terminal error on piped non-TTY stdin, and exercise spiel user list and spiel user delete against test PostgreSQL.
- **Contracts & Decisions:**
  - Because internal/auth in m0 only declares SessionCookieName, ErrNotImplemented, User, Session, SessionRef, RevocationHandler, and an empty Service struct, unit and integration auth tests stay strictly compilable against m0 stubs by combining real db/redisstore/PubSub integration checks with AST contract assertions over internal/auth source files rather than referencing missing symbols directly.
  - Integration and e2e tests fail explicitly (not skip) when db.Open, redisstore.Open, or redisstore.Ping return ErrNotImplemented, or when the compiled CLI binary emits the m0 stub message 'spiel CLI not yet implemented'; they only skip on real service unavailability when SPIEL_TEST_REQUIRE_SERVICES is not set to 1.
  - Only new non-empty files under tests/ were created; zero existing tests or files outside tests/ were modified, and no long dashes (U+2014 or U+2013) were used.
  - Verified compilation via go test -race -tags="integration e2e" -c -o /dev/null ./tests/unit/auth/... ./tests/integration/auth/... ./tests/e2e/cli/... (exit 0) and confirmed red failures via go test -race -tags="integration e2e" ./tests/unit/auth/... ./tests/integration/auth/... ./tests/e2e/cli/... (exit 1, FAIL in all three packages).

## m3: Static datasets, loaders, and startup validation

- **Role:** test
- **Summary:** Added upfront m3 dataset unit tests and deterministic valid/invalid fixtures under tests/ covering embedded data/ bundle loading, tests/testdata/ fixtures, invalid fixture rejection, SPIEL_DATA_DIR fail-fast behavior without fallback, and Higher/Lower non-finite/duplicate/empty-label validation. Verified tests compile cleanly with go test -race -c and fail red on all cases against the current m0 stubs.
- **Key Files:**
  - `tests/unit/dataset/loader_test.go`: Black-box unit tests (package dataset_test) verifying dataset.LoadAll on data/, tests/testdata/, tests/testdata/invalid/, SPIEL_DATA_DIR overrides, and Higher/Lower validation edge cases while rejecting ErrNotImplemented as a red failure.
  - `tests/testdata/wordle/answers.txt`: Deterministic valid fixture containing 365 sorted unique lowercase 5-letter ASCII Wordle answer words.
  - `tests/testdata/wordle/guesses.txt`: Deterministic valid fixture containing 10 additional lowercase 5-letter ASCII Wordle guess words.
  - `tests/testdata/krillion/pack.json`: Deterministic valid Krillion pack fixture with 7 prompts covering all 6 tiers and zero normalized collisions.
  - `tests/testdata/wordbomb/words.txt`: Deterministic valid Word Bomb dictionary fixture containing 10,000 sorted unique lowercase ASCII alphabetic words.
  - `tests/testdata/higherlower/deck.json`: Deterministic valid Higher/Lower deck fixture with 20 items, unique IDs, clear metric_label/unit/source, and finite numeric values.
  - `tests/testdata/invalid/krillion_dup_norm.json`: Invalid Krillion pack fixture where two distinct canonical_id entries normalize to the same string (article stripping collision).
  - `tests/testdata/invalid/krillion_bad_tier.json`: Invalid Krillion pack fixture containing an unrecognized tier enum value.
  - `tests/testdata/invalid/higherlower_few_items.json`: Invalid Higher/Lower deck fixture with only 5 items (below the 20-item minimum).
  - `tests/testdata/invalid/wordle_short.txt`: Invalid Wordle answer list fixture with only 5 words (below the 365-word minimum).
- **Contracts & Decisions:**
  - Because data/ and tests/testutil/fixtures.go do not exist yet on m0 stubs, tests/unit/dataset/loader_test.go avoids importing spiel/data or spiel/tests/testutil and instead reads data/ and tests/testdata/ via os.DirFS so the test package compiles cleanly against m0 stubs.
  - Negative validation tests (TestLoadAll_InvalidFixtures, TestLoadAll_DataDirNoFallback, TestLoadAll_HigherLowerNonFinite) assert errors.Is(err, dataset.ErrNotImplemented) is false so they fail red on the current m0 stub rather than passing falsely.
  - All generated valid fixtures under tests/testdata/ meet every minimum validation constraint defined in spec.md Section 8.5 so they remain usable unchanged across m3 and later milestones.
  - Only new non-empty files under tests/ were created; no existing tests or files outside tests/ were modified, no git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified compilation via go test -race -c -o /dev/null ./tests/unit/dataset/... (exit 0) and confirmed red failure via go test -race -v ./tests/unit/dataset/... (exit 1, all 5 top-level test functions failing cleanly on missing data/ or ErrNotImplemented).

## m4: Wordle and Krillion game plugins

- **Role:** test
- **Summary:** Added upfront m4 unit tests under tests/unit/games/wordle/ and tests/unit/games/krillion/ covering Wordle evaluation, plugin lifecycle, reveal boundaries, and opponent-board secrecy, plus Krillion normalization, fuzzy matching, protected niche tiers, zero-answer disclosure, anti-probing, collision penalties, and snapshot determinism. Verified all test packages compile cleanly under go test -race -c and go vet, and fail red on all 14 test functions against the current m0 stubs.
- **Key Files:**
  - `tests/unit/games/wordle/eval_test.go`: Black-box unit test verifying internal/games/wordle/eval.go declares pure deterministic TileState (absent/present/correct) and two-pass EvaluateGuess(target, guess string) [5]TileState without rand or time imports.
  - `tests/unit/games/wordle/plugin_test.go`: Black-box unit tests verifying Wordle plugin file layout, strict isolation, full game.Plugin method set, invalid_word private event without consuming guesses, reveal boundary and color-only opponent boards, PCG determinism and SeenIDs/UsedIDs replay tracking, scoring/tie-breaks, and snapshot serialization.
  - `tests/unit/games/krillion/normalize_test.go`: Black-box unit test verifying internal/games/krillion/normalize.go declares pure Normalize(input string) string using NFKC/NFD normalization, unicode.Mn stripping, IsLetter/IsDigit filtering, and leading article stripping for the/a/an.
  - `tests/unit/games/krillion/matcher_test.go`: Black-box unit tests verifying internal/games/krillion/matcher.go declares MatchCandidate, MatchAnswer, and Levenshtein with candidate rune-length fuzzy thresholds (<6 exact, 6..10 dist <=1, >=11 dist <=2), protected deep_cut/krillion exact-only tiers, and deterministic tie-breaking on Distance, Points, and CanonicalID.
  - `tests/unit/games/krillion/plugin_test.go`: Black-box unit tests verifying Krillion plugin file layout, strict isolation, full game.Plugin method set, zero-answer-disclosure JSON tag audit in view.go, preview/anti-probing rules (120-byte cap, 750ms rate_limited, 8 attempts, invalid_answer), collision floor halving and ModeDaily config override, 350 win threshold, next_round early advance, and deterministic snapshot serialization.
- **Contracts & Decisions:**
  - Because internal/games/wordle and internal/games/krillion do not exist yet on m0 stubs (and internal/dataset only has minimal stub structs), tests under tests/unit/games/wordle and tests/unit/games/krillion follow the same go/ast contract pattern established in tests/unit/auth so they compile cleanly without referencing missing packages/symbols and fail red on the current m0 stubs.
  - Strict plugin isolation is checked across all required source files for both games: forbidden imports include internal/api, internal/ws, internal/room, internal/stats, internal/auth, internal/db, internal/redisstore, and sibling internal/games/* packages.
  - View-layer security invariants are enforced at the AST level: Wordle opponent view structs must never expose letters/word/guesses/target_word and target_word must use omitempty; Krillion view.go must never expose canonical_id, canonical, aliases, answer_pool, answers, entries, or valid_answer JSON fields.
  - Both game plugins are verified to implement all 14 game.Plugin interface methods plus New constructor, avoid crypto/rand and time.Now(), persist math/rand/v2 PCG uint64 state fields and forfeited flags, and serialize state with encoding/json.
  - Only new non-empty files under tests/ were created; no existing tests or files outside tests/ were modified, no git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified compilation with go test -race -c -o /dev/null ./tests/unit/games/wordle/... and ./tests/unit/games/krillion/... (exit 0), go vet (exit 0), and confirmed red failures with go test -race -v ./tests/unit/games/wordle/... ./tests/unit/games/krillion/... (exit 1, all 6 Wordle tests and all 8 Krillion tests failing cleanly on missing plugin directories).

## m5: Word Bomb, Higher/Lower plugins, and registry

- **Role:** test
- **Summary:** Added upfront m5 unit tests under tests/ covering Word Bomb fragment index and plugin contracts, Higher/Lower plugin contracts, cross-plugin/core isolation checks, and games.RegisterAll registration. Verified all three test packages compile cleanly under go test -race and go vet, and fail red on the current m0 stubs.
- **Key Files:**
  - `tests/unit/games/wordbomb/index_test.go`: Black-box AST contract test verifying internal/games/wordbomb/index.go declares FragmentIndex, BuildFragmentIndex, and PickFragment with minCandidates -> 5 -> 1 -> ("", false) exhaustion fallback and no crypto/rand or time imports.
  - `tests/unit/games/wordbomb/plugin_test.go`: Black-box AST contract tests verifying Word Bomb plugin file layout, strict isolation, full game.Plugin method set, fuse decay (3500ms floor, 250ms step), burned/used words, typing SkipCheckpoint with 64-char cap, 21/26-letter bonus checklist, Solo extra.best_word_streak, and deterministic PCG snapshot serialization.
  - `tests/unit/games/higherlower/plugin_test.go`: Black-box AST contract tests verifying Higher/Lower plugin file layout, strict isolation, full game.Plugin method set, same-deck pairing and ModeSolo chaining, Item B hidden value during playing and exact ties, Showdown/Elimination scoring and round_ms timeouts, next_round action, and deterministic PCG snapshot serialization.
  - `tests/unit/arch/plugins_test.go`: Architecture tests confirming zero cross-plugin or forbidden core imports inside internal/games/* and verifying games.RegisterAll registers higherlower, krillion, wordbomb, and wordle into game.Registry.
- **Contracts & Decisions:**
  - Did not modify existing tests/unit/arch/imports_test.go; added cross-plugin isolation and games.RegisterAll checks in new file tests/unit/arch/plugins_test.go to honor the create-only rule under tests/.
  - Because internal/games/wordbomb and internal/games/higherlower do not exist yet on m0 stubs, those unit tests follow the go/ast contract pattern established in m4 so they compile cleanly without referencing missing packages and fail red on the m0 stubs.
  - TestArch_RegisterAllRegistersFourPlugins invokes the real games.RegisterAll stub with an empty dataset.Bundle and fails red on ErrNotImplemented.
  - Only new non-empty files under tests/ were created; no files outside tests/ were modified, no git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified with go test -race -v ./tests/unit/games/wordbomb/... ./tests/unit/games/higherlower/... ./tests/unit/arch/... (exit 1, FAIL in all three packages) and go vet (exit 0).

## m6: Stats persistence, room actors, and recovery

- **Role:** test
- **Summary:** Added upfront m6 unit and integration tests under tests/ covering room code generation, game-agnostic session scoreboard calculation, stats persistence/idempotency/deleted-user guard/daily streaks/leaderboard secrecy, room actor overload/skip-checkpoint/reconnect grace/host migration/kick/deleted-user/solo exemption/daily reservation races, and restart recovery. Verified all four test packages pass go vet -tags=integration and compile cleanly with go test -race -tags=integration -c, and fail red on the current m0 stubs for go test -race -tags=integration ./tests/unit/room/... ./tests/integration/stats/... ./tests/integration/room/... ./tests/unit/arch/....
- **Key Files:**
  - `tests/unit/room/code_test.go`: Validates room.CodeLength (4), room.CodeAlphabet (31 unique unambiguous chars excluding 0/O/1/I/L), and AST contracts for internal/room/code.go declaring GenerateCode() (string, error) using crypto/rand.
  - `tests/unit/room/scoreboard_test.go`: Validates AST contracts for internal/room/scoreboard.go declaring game-agnostic ComputeSessionDeltas(results []game.PlayerResult, activeCount int) map[uuid.UUID]int using Rank, Won bonus, and zero clamping.
  - `tests/integration/stats/persistence_test.go`: Build-tagged integration tests calling (*stats.Service).FinishMatch on the stub and checking PostgreSQL readiness plus AST contracts on internal/stats/store.go and internal/stats/service.go for idempotent FinishMatch, MergeExtra, FOR KEY SHARE deleted-user guard, out-of-order daily streak updates, ReserveDaily/AbandonDailyIfMissing, and seed-free stats/leaderboard queries.
  - `tests/integration/room/lifecycle_test.go`: Build-tagged integration tests checking room constants (ActionQueueCap, KickCooldown, MaxHostedRooms, MaxSoloSessions, MaxRoomOccupancy), Redis readiness, and AST contracts on internal/room/actor.go, manager.go, and solo.go for overload/SkipCheckpoint, reconnect grace and host migration, kicks and deleted-user handling, multiplayer abandon vs solo/daily exemption, and daily reservation races.
  - `tests/integration/room/recovery_test.go`: Build-tagged integration test checking Redis readiness and AST contracts on internal/room/recovery.go for (*Manager).Recover using SCAN (never KEYS), UnmarshalState, resetting multiplayer connected seats to reconnecting with tab_count reset, overdue OnTick looping, and restoring match metadata.
- **Contracts & Decisions:**
  - Because internal/room and internal/stats in m0 only declare minimal stub types and FinishMatch returning ErrNotImplemented (and internal/db and internal/redisstore return ErrNotImplemented), the new tests combine direct stub assertions and exported constant checks with go/ast contract checks following the pattern established in m2, m4, and m5 so all packages compile cleanly on m0 stubs and fail red.
  - Created only 5 new non-empty files under tests/ (tests/unit/room/code_test.go, tests/unit/room/scoreboard_test.go, tests/integration/stats/persistence_test.go, tests/integration/room/lifecycle_test.go, tests/integration/room/recovery_test.go); did not modify or delete any prior tests (including tests/unit/arch/imports_test.go and tests/unit/arch/plugins_test.go) or touch any file outside tests/.
  - No git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified go vet -tags=integration and go test -race -tags=integration -c -o /dev/null passed with exit code 0 across all four packages.
  - Verified go test -race -tags=integration -v ./tests/unit/room/... ./tests/integration/stats/... ./tests/integration/room/... ./tests/unit/arch/... exited 1 with clean red failures in all four packages against the current m0 stubs.

## m7: WebSocket hub, HTTP API server, and serve CLI

- **Role:** test
- **Summary:** Added upfront m7 unit, e2e, and architecture tests under tests/ covering WebSocket Origin validation and protocol constants, HTTP security headers, CSRF enforcement, API/game static fallback and slug validation, auth/ownership/rate-limit contracts, subscribe-before-snapshot ordering and tab/frame caps, live session revocation and graceful shutdown, and restricting internal/games imports to internal/cli/serve.go. Verified all four packages pass go vet -tags=e2e, compile cleanly with go test -race -tags=e2e -c, and fail red on the current m0 stubs for go test -race -tags=e2e ./tests/unit/ws/... ./tests/unit/api/... ./tests/e2e/api/... ./tests/unit/arch/....
- **Key Files:**
  - `tests/unit/ws/origin_test.go`: Validates internal/ws protocol constants (MaxFrameBytes, MaxMsgsPerSecond, KeepaliveInterval, MaxTabsPerUserScope, CloseSessionRevoked, CloseKicked) and AST contract for internal/ws/origin.go declaring ValidateOrigin(originHeader string, baseURL *url.URL) error rejecting null/missing origins and checking EffectivePort and case-insensitive scheme/host matching.
  - `tests/unit/api/middleware_test.go`: Exercises api.New(deps).Handler() via httptest for SecurityHeaders (nosniff, DENY, no-referrer, exact ws:// connect-src CSP without wildcards), RequireCSRF (403 forbidden JSON on missing/mismatched X-Requested-With for POST/PUT/PATCH/DELETE, pass on valid header), and StaticHandlers (JSON 404 on unknown /api/* with no index.html fallback, 404 on unknown/traversal /games/<slug>/* paths).
  - `tests/e2e/api/security_test.go`: Build-tagged e2e tests exercising httptest.NewServer for unauthenticated 401 on protected /api/* and /ws routes and public /healthz, plus AST contracts on internal/ws/handler.go, internal/ws/hub.go, internal/ws/client.go, internal/api/auth_handlers.go, and internal/cli/serve.go for origin/query/ownership checks, login rate limiting, subscribe-before-snapshot ordering, TargetUserID filtering, updated_personal_streak injection, tab/frame caps, live revocation, and graceful 1001 shutdown.
  - `tests/unit/arch/serve_imports_test.go`: Architecture test confirming no production Go file under cmd/ or internal/ (outside internal/games/ itself) imports spiel/internal/games except internal/cli/serve.go, and verifying internal/cli/serve.go exists and imports spiel/internal/games.
- **Contracts & Decisions:**
  - Did not modify existing tests/unit/arch/imports_test.go or tests/unit/arch/plugins_test.go; added the m7 internal/cli/serve.go import-exclusivity check in a new file tests/unit/arch/serve_imports_test.go to satisfy the create-only rule under tests/.
  - Because internal/ws/origin.go, hub.go, handler.go, client.go, internal/api/middleware.go, static_handlers.go, auth_handlers.go, and internal/cli/serve.go do not exist yet on m0 stubs, tests combine real httptest checks against api.New(deps).Handler() and exported ws constants with go/ast and source contract checks following the m2/m4/m5/m6 convention so all packages compile cleanly on m0 stubs and fail red.
  - TestStaticHandlers_NoAPIFallbackAndSlugCheck checks /games/../secret/game.js returns 404; Go's default http.ServeMux returns 307 redirect for uncleaned .. segments unless normalized/rejected before mux, keeping the traversal guard strict per tests-plan.md.
  - Created only 4 new non-empty files under tests/ (tests/unit/ws/origin_test.go, tests/unit/api/middleware_test.go, tests/e2e/api/security_test.go, tests/unit/arch/serve_imports_test.go); no files outside tests/ were touched, no git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified go vet -tags=e2e and go test -race -tags=e2e -c -o /dev/null passed with exit code 0 across all four packages, and go test -race -tags=e2e -v ./tests/unit/ws/... ./tests/unit/api/... ./tests/e2e/api/... ./tests/unit/arch/... exited 1 with FAIL in all four packages on the current m0 stubs.

## m8: Embedded platform shell UI and hub components

- **Role:** test
- **Summary:** Added upfront m8 web security and shell-embed unit tests in tests/unit/web/security_test.go covering unsafe DOM sinks, inline styles/tags, external asset URLs, responsive 100dvh and prefers-reduced-motion CSS, and required embedded shell files. Verified the package passes go vet and compiles cleanly with go test -race -c, and fails red across all 5 test functions on the current m0 stubs where web/ does not exist.
- **Key Files:**
  - `tests/unit/web/security_test.go`: Black-box unit tests (package web_test) scanning web/ for forbidden DOM sinks (innerHTML, outerHTML, insertAdjacentHTML, document.write, inline script bodies), style-src 'self' violations (inline style attributes, setAttribute style, style tags), external http/https asset URLs, core shell CSS 100dvh and prefers-reduced-motion rules, and web/embed.go plus all required shell files.
- **Contracts & Decisions:**
  - Because web/ does not exist yet on the current m0 stubs, tests/unit/web/security_test.go avoids importing spiel/web directly and instead resolves the repo root via runtime.Caller(0) to inspect web/ and web/embed.go from disk so the test package compiles cleanly and fails red until m8 creates web/.
  - TestWebSecurity_NoUnsafeDOMSinks, TestWebSecurity_NoInlineStylesOrTags, and TestWebSecurity_NoExternalAssetURLs recursively scan all matching files under web/ so they will automatically cover web/games/* plugin directories introduced in m9 as well.
  - TestWebEmbed_ShellFilesPresent checks web/embed.go declares package web, //go:embed patterns (index.html, favicon.svg, css/*, js/*, js/components/*), and var FS embed.FS, and verifies all 22 required shell HTML/SVG/CSS/JS files from architecture.md exist and are non-empty.
  - Created only one new non-empty file under tests/ (tests/unit/web/security_test.go); no prior tests or files outside tests/ were modified, no git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified go vet ./tests/unit/web/... and go test -race -c -o /dev/null ./tests/unit/web/... passed with exit code 0, and go test -race -v ./tests/unit/web/... exited 1 with FAIL on all 5 test functions due to missing web/ directory.

## m9: Per-game frontend plugins and bespoke themes

- **Role:** test
- **Summary:** Added upfront m9 unit tests in tests/unit/web/plugins_test.go and tests/unit/api/static_games_test.go covering all four frontend game plugins (wordle, krillion, wordbomb, higherlower), their web/embed.go inclusion, bespoke theme.css prefers-reduced-motion scoping, XSS/CSP/external-URL hygiene, and static handler serving/rejection of registered game assets. Verified both packages pass go vet and compile cleanly with go test -race -c, and fail red on the current m0 stubs for go test -race ./tests/unit/web/... ./tests/unit/api/....
- **Key Files:**
  - `tests/unit/web/plugins_test.go`: Validates web/embed.go includes games/* assets, all four web/games/<slug>/game.js and theme.css files exist and are non-empty, each game.js exports default with matching slug, themeClass, mount, and update/event/unmount hooks, each theme.css honors prefers-reduced-motion and scopes styles properly, and plugin JS/CSS files pass DOM-sink, inline-style, and external-URL hygiene checks.
  - `tests/unit/api/static_games_test.go`: Registers stub game.Plugin implementations for wordle, krillion, wordbomb, and higherlower without importing internal/games/*, serves os.DirFS(web) via api.New(deps).Handler(), and asserts 200 responses with proper Content-Type for /games/<slug>/game.js and /games/<slug>/theme.css plus 404 (no index.html fallback) for disallowed files, unknown slugs, and path-traversal attempts.
- **Contracts & Decisions:**
  - Did not modify existing tests/unit/web/security_test.go or tests/unit/api/middleware_test.go; placed the m9 checks in new files tests/unit/web/plugins_test.go and tests/unit/api/static_games_test.go to honor the create-only rule under tests/.
  - Because web/ does not exist yet on the current m0 stubs, tests/unit/api/static_games_test.go avoids importing spiel/web directly and loads web/ via os.DirFS while failing red on missing web/.
  - Used a local stubGamePlugin implementing game.Plugin in tests/unit/api/static_games_test.go so the test registers all four launch slugs in game.Registry without violating plugin isolation by importing internal/games/*.
  - Created only two new non-empty files under tests/; no prior tests or files outside tests/ were touched, no git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used.
  - Verified go vet ./tests/unit/web/... ./tests/unit/api/... and go test -race -c -o /dev/null passed with exit code 0, and go test -race -v ./tests/unit/web/... ./tests/unit/api/... exited 1 with FAIL in both packages on the current m0 stubs.

## m10: Full-stack E2E game verification and UI guide

- **Role:** test
- **Summary:** Added upfront m10 full-stack E2E game verification tests under tests/e2e/games/ and the optional browser UI smoke verification matrix in tests/e2e/ui/README.md covering Krillion zero-answer-leak and collision penalties, Wordle multiplayer race and reveal boundaries, Word Bomb turn/typing/solo-survival invariants, Higher/Lower showdown/elimination/solo invariants, and responsive mobile/desktop checks. Verified all packages pass go vet -tags="integration e2e" and compile cleanly with go test -race -tags="integration e2e" -run=^$, and confirmed red failures against the current m0 stubs across tests/e2e/games, tests/unit/arch, and tests/unit/web.
- **Key Files:**
  - `tests/e2e/games/krillion_zero_leak_test.go`: Build-tagged e2e test (package games_test) with shared repo/AST/service-readiness helpers verifying PostgreSQL/Redis readiness, zero answer/alias/canonical_id/seed disclosure in Krillion view.go, stats_handlers.go, and web/games/krillion/game.js, plus collision, anti-probing, daily lock/resume, and solo SeenIDs/UsedIDs contracts.
  - `tests/e2e/games/wordle_race_test.go`: Build-tagged e2e test verifying Wordle target_word omitempty secrecy, seed exclusion, EvaluateGuess/invalid_word/TargetUserID/SeenIDs/UsedIDs/ModeDaily contracts, snapshot serialization, daily_completions/daily_streak persistence, and frontend plugin presence.
  - `tests/e2e/games/wordbomb_match_test.go`: Build-tagged e2e test verifying Word Bomb SkipCheckpoint/typing ephemeral flow in plugin.go and room/actor.go, fuse decay (3500/250) and 64-char draft cap, Solo Survival extra.best_word_streak with HasWinCondition, seed exclusion, snapshot serialization, and frontend plugin presence.
  - `tests/e2e/games/higherlower_match_test.go`: Build-tagged e2e test verifying Higher/Lower showdown/elimination/HasWinCondition/next_round/round_ms/elapsed_ms contracts, omitempty hidden Item B value and seed exclusion, snapshot serialization, and frontend plugin presence.
  - `tests/e2e/ui/README.md`: Optional Playwright and manual browser smoke verification matrix for 375x667 mobile (100dvh, soft keyboard, >= 44px tap targets, Wordle touch keyboard, bottom-sheet drawers) and 1440x900 desktop (live sidebars, arrow keys, colorblind toggle, bespoke themes, prefers-reduced-motion, zero secret disclosure, CSP).
- **Contracts & Decisions:**
  - Because internal/games/*, internal/room/actor.go, internal/room/solo.go, internal/stats/store.go, internal/api/stats_handlers.go, and web/ do not exist yet on m0 stubs, tests/e2e/games/ follows the repo convention established in m2/m4/m5/m6/m7 by combining live db.Open/redisstore.Open readiness checks (failing on ErrNotImplemented) with go/ast JSON-tag audits and source contract checks so tests compile cleanly and fail red on m0 stubs.
  - Created only 5 new non-empty files under tests/ (4 Go test files in tests/e2e/games/ and 1 README in tests/e2e/ui/); no prior tests or files outside tests/ were modified or deleted.
  - No git commit/checkout/reset/branch commands were run, and no long dashes (U+2014 or U+2013) were used in any created file or report.
  - Verified go vet -tags="integration e2e" ./tests/e2e/... ./tests/unit/arch/... ./tests/unit/web/... and go test -race -tags="integration e2e" -run=^$ ./tests/e2e/... ./tests/unit/arch/... ./tests/unit/web/... exited 0 across all 5 packages (api, cli, games, arch, web).
  - Verified go test -race -tags="integration e2e" -v ./tests/e2e/games/... ./tests/unit/arch/... ./tests/unit/web/... exited 1 with clean red failures across all 4 new E2E game tests plus arch and web on the current m0 stubs.


## Audit Remediation

- **Role:** test
- **Summary:** Relaxed `RULES.md` Rule 3 per owner approval to replace upfront `m0`-stub AST/substring checks with real behavioral unit, integration, and E2E tests and remove stale `ErrNotImplemented` references.
- **Note on Prior Entries:** Earlier `m2`-`m10` entries accurately noted the `go/ast` stub workaround used under the previous create-only rule; those static checks did not execute production code paths (and `Logger: nil` masked the HTTP `501` WS hijack bug).
