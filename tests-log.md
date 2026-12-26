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
