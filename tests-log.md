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
