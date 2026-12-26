## m0: Bootstrap Go module, compose stack, and test harness

- **Role:** dev
- **Summary:** Bootstrapped Milestone 0 (m0) for project spiel: updated .gitignore preserving .workflow/ and .keel.json, initialized go.mod and go.sum with approved pure-Go dependencies, added compose.yml and .golangci.yml, created the tests/ directory hierarchy, and implemented compilable public stubs across cmd/spiel and internal/* per architecture.md. Verified CGO_ENABLED=0 build, go vet, test compilation, and go test -race all exit with status 0.
- **Key Files:**
  - `.gitignore`: Preserves .workflow/ and .keel.json entries and ignores compiled binaries, test/coverage outputs, env files, tmp/, and .DS_Store.
  - `go.mod`: Defines module spiel with the approved pure-Go dependencies (google/uuid, jackc/pgx/v5, redis/go-redis/v9, coder/websocket, x/crypto, x/term, x/text).
  - `go.sum`: Pins checksums for direct and transitive Go module dependencies.
  - `compose.yml`: Defines local postgres:17-alpine and redis:7-alpine (--maxmemory 128mb --maxmemory-policy noeviction) services with healthchecks matching spec.md Section 11.
  - `.golangci.yml`: Configures Go linter checks with integration and e2e build tags.
  - `cmd/spiel/main.go`: Entrypoint delegating execution to internal/cli.Run.
  - `internal/game/types.go`: Defines shared game mode, metadata, config schema, match init, action, event, transition, and result types.
  - `internal/game/config_schema.go`: Provides DefaultConfig helper for plugin configuration schemas.
  - `internal/game/plugin.go`: Defines the game.Plugin interface including MergeExtraStats and MarshalState/UnmarshalState.
  - `internal/game/registry.go`: Implements game.Registry with slug validation, duplicate rejection, and deterministic ordering.
  - `internal/game/seed.go`: Implements RandomSeed and HMAC-SHA256 DailySeed masked by math.MaxInt64.
  - `internal/apperr/errors.go`: Centralizes all 25 standard snake_case error codes, Error wrapper, and HTTPStatusFor mapping.
  - `internal/config/config.go`: Public Config struct, EffectivePort helper, and compilable loader/validation/IP extraction stubs.
  - `internal/db/postgres.go`: Compilable stub for db.Open returning *pgxpool.Pool.
  - `internal/db/migrate.go`: Compilable stub for db.Migrate.
  - `internal/redisstore/client.go`: Defines spiel: key helpers, Client, RoomRecord, PlayerSeat, SoloRecord, Envelope, RevocationEvent, and PubSub stubs.
  - `internal/auth/service.go`: Defines SessionCookieName, User, Session, SessionRef, RevocationHandler interface, and Service stub.
  - `internal/dataset/loader.go`: Defines dataset Bundle and per-game data struct stubs plus LoadAll signature.
  - `internal/games/register.go`: Defines RegisterAll stub importing only internal/game and internal/dataset.
  - `internal/stats/service.go`: Defines ReserveDaily/FinishMatch input and output structs and Service stub.
  - `internal/room/types.go`: Defines room constants, PlayerSnapshot, RoomSnapshot, and Manager stub.
  - `internal/ws/protocol.go`: Defines WebSocket limits, close codes, message constants, envelope structs, Hub, and Handler stubs.
  - `internal/api/server.go`: Defines API Dependencies, Server, New, and Handler stubs.
  - `internal/cli/cli.go`: Defines CLI Run stub returning non-zero until m2 implements user subcommands.
- **Contracts & Decisions:**
  - Kept strict plugin isolation across all stubs: core packages never import internal/games/* or reference concrete game slug literals.
  - Created empty tests/ subdirectories (testutil, testdata, unit, integration, e2e) without adding files inside tests/ to respect the developer LLM rule.
  - Deferred go:embed directives in internal/db and web/data until migrations and static assets are added in m1, m3, and m7 so all packages compile cleanly.
  - Ran go get and go mod tidy to pin the approved pure-Go dependencies; Go resolved go.mod to go 1.26.0 compatible with the installed Go 1.27.5 toolchain.

## m1: Core config, error codes, PostgreSQL, and Redis stores

- **Role:** dev
- **Summary:** Fixed the remaining milestone m1 architecture test failures in internal/games/register.go and internal/cli/serve.go while keeping the existing config, error code, PostgreSQL, and Redis store implementations intact. Verified build, go vet, test compilation, and all m1 tests with -race and -tags=integration pass.
- **Key Files:**
  - `internal/games/register.go`: Implements RegisterAll to register placeholder game.Plugin entries for higherlower, krillion, wordbomb, and wordle with non-nil registry and dataset bundle checks.
  - `internal/cli/serve.go`: Provides RegisterGames as the single file outside internal/games allowed to import spiel/internal/games and invoke games.RegisterAll.
- **Contracts & Decisions:**
  - Used a minimal placeholderPlugin implementing game.Plugin in internal/games/register.go so TestArch_RegisterAllRegistersFourPlugins passes without prematurely implementing milestone m4/m5 game logic or creating sibling plugin packages.
  - Created internal/cli/serve.go with an exported RegisterGames helper that imports spiel/internal/games and delegates to games.RegisterAll, satisfying TestArch_OnlyServeImportsGames and keeping go vet clean.
  - Left tests/, governance docs, dev-log.md, tests-log.md, .keel.json, .workflow/, and .gitignore untouched, and ran no git state-mutating commands.
  - Verified CGO_ENABLED=0 build, go vet -tags="integration e2e" ./..., test compilation, and go test -race -tags=integration across tests/unit/config, tests/unit/arch, tests/integration/db, and tests/integration/redis all exited with code 0.
