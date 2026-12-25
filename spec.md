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
2. **Zero Secret Leakage in Wire Payloads:** Game plugins **must** project state through `ViewForPlayer(state, playerID)` before anything touches the network. Secret targets (Wordle solution, Higher/Lower hidden metric, and **all Krillion answer pools**) must never be serialized to clients.
3. **Single-Writer Room Concurrency:** Each active room runs a dedicated goroutine (actor) consuming actions and ticks sequentially from a bounded channel. No two goroutines mutate the same match state concurrently, eliminating lock-order deadlocks and timer race conditions.
4. **Strict Plugin Isolation:** Core packages (`internal/room`, `internal/ws`, `internal/api`, `internal/stats`) must never import any concrete game package or branch on a game slug. All game behavior flows strictly through the `game.Plugin` interface.
5. **Bounded Memory:** Dictionaries, substring indexes, and static datasets are loaded read-only into memory once at startup and shared safely across all rooms without per-room copies.

---

## 3. Configuration (Environment Variables)

Spiel reads environment variables directly (no implicit `.env` auto-loading).

| Variable | Default | Purpose |
| --- | --- | --- |
| `SPIEL_ADDR` | `:8080` | HTTP/WebSocket listen address |
| `SPIEL_BASE_URL` | `http://localhost:8080` | Canonical origin for WebSocket Origin checks & invite links |
| `SPIEL_DATABASE_URL` | *(required)* | PostgreSQL connection URI |
| `SPIEL_REDIS_URL` | *(required)* | Redis connection URI (`redis://127.0.0.1:6379/0`) |
| `SPIEL_DATA_DIR` | `./datasets` | Optional override directory for game datasets (falls back to embedded datasets) |
| `SPIEL_DB_MAX_CONNS` | `10` | PostgreSQL pool cap (`2..25`) |
| `SPIEL_SESSION_TTL` | `720h` (30d) | Authenticated browser session lifetime |
| `SPIEL_ROOM_IDLE_TTL` | `2h` | Auto-close empty/idle rooms after this duration |
| `SPIEL_RECONNECT_GRACE` | `60s` | Seat reservation window when a player disconnects mid-match |
| `SPIEL_SECURE_COOKIES` | `true` | Sets `Secure` attribute on session cookies (`false` for plain HTTP local dev) |
| `SPIEL_TRUST_PROXY` | `false` | Reads real client IP from `SPIEL_REAL_IP_HEADER` when `true` |
| `SPIEL_REAL_IP_HEADER` | `X-Real-IP` | Trusted proxy header for login rate limiting |

---

## 4. Modular Game Plugin Architecture

### 4.1 Backend Plugin Contract (`internal/game`)

Every game lives in `internal/games/<slug>/` and implements `game.Plugin`:

```go
type Plugin interface {
    // Static metadata rendered by the lobby & game picker
    Meta() Metadata // Slug, Name, Tagline, MinPlayers, MaxPlayers, SupportsSolo, SupportsDaily, ThemeSlug

    // Declarative lobby settings rendered dynamically by the core UI
    ConfigSchema() []ConfigField // e.g., round_seconds, lives, mode ("showdown"|"elimination")
    ValidateConfig(raw json.RawMessage) (json.RawMessage, error)

    // Lifecycle & state transitions (pure/deterministic given seed & clock)
    NewMatch(ctx MatchInitContext) (State, error) // Seed, Players, Mode (solo|daily|multi), Config
    HandleAction(state State, playerID uuid.UUID, action Action, now time.Time) (Transition, error)
    OnTick(state State, now time.Time) (Transition, error)
    OnPlayerDisconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)
    OnPlayerReconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)

    // Wire projection & completion
    ViewForPlayer(state State, viewerID uuid.UUID) (json.RawMessage, error) // viewerID == uuid.Nil for spectators
    MatchResult(state State) (*MatchResult, bool)                           // Returns final scores/winners once finished

    // Serialization for Redis snapshot persistence
    MarshalState(state State) ([]byte, error)
    UnmarshalState(data []byte) (State, error)
}

```

* **`Transition`** carries: updated `State`, optional `NextTickAt *time.Time` (so turnless/event-driven games like Wordle don't spin timers unnecessarily), optional lightweight `Events []RoomEvent` (e.g., sound/animation cues like `bomb_exploded`, `round_advance`), and a `Finished bool` flag.
* **Registration:** A single bootstrap file (`internal/games/register.go`) registers enabled plugins into `game.Registry`. Removing or adding a game is a one-line change.

### 4.2 Frontend Plugin Contract (`web/games/<slug>/`)

Each game owns a self-contained directory containing `game.js` and `theme.css`:

```js
export default {
  slug: "krillion",
  themeClass: "theme-krillion",
  mount(containerEl, ctx) {
    // ctx provides: sendAction(type, payload), onState(cb), onEvent(cb),
    // currentUser, isSpectator, roomMeta, audioCue(name)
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
* `spiel user add --username <name> [--display-name "<label>"] [--admin]` (no-echo TTY password prompt)
* `spiel user passwd --username <name>` (revokes all active sessions for that user)
* `spiel user delete --username <name>`
* `spiel user list`


* **Password Hashing:** Argon2id (`memory=32 MiB`, `iterations=3`, `parallelism=1`, 16-byte salt, 32-byte key), gated by a 2-slot concurrency semaphore to bound peak RAM.
* **Sessions:** 32 bytes from `crypto/rand`, base64url encoded, stored as `SHA-256` hash in PostgreSQL `sessions`. Cookie flags: `HttpOnly; SameSite=Lax; Path=/` (plus `Secure` when `SPIEL_SECURE_COOKIES=true`).
* **CSRF & WebSocket Origin Security:**
* All mutating `/api/*` endpoints require `X-Requested-With: spiel`.
* `GET /ws` strictly validates the `Origin` header against `SPIEL_BASE_URL` and requires a valid session cookie before upgrading (preventing Cross-Site WebSocket Hijacking).


* **Rate Limiting:** Bounded per-IP token bucket on `POST /api/auth/login` (5 req/min, burst 10) and per-connection WebSocket message throttling (e.g., 20 msgs/sec, max 16 KiB frame size) to guard against runaway clients.
* **Security Headers:** `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and strict CSP (`default-src 'self'; connect-src 'self' ws: wss:`).

---

## 6. Data Model (PostgreSQL & Redis)

### 6.1 PostgreSQL (Persistent Records)

Embedded idempotent SQL migrations run automatically on startup via `schema_migrations`.

* **`users`:** `id UUID PK`, `username TEXT UNIQUE NOT NULL` (`^[a-z0-9._-]{2,32}$`), `display_name TEXT NOT NULL`, `avatar_color TEXT NOT NULL`, `password_hash TEXT NOT NULL`, `role TEXT CHECK (role IN ('admin','user'))`, `created_at TIMESTAMPTZ`.
* **`sessions`:** `token_hash BYTEA PK`, `user_id UUID FK -> users ON DELETE CASCADE`, `expires_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ`.
* **`matches`:** `id UUID PK`, `game_slug TEXT NOT NULL`, `mode TEXT CHECK (mode IN ('solo','daily','multiplayer'))`, `room_code TEXT NULL`, `seed BIGINT NOT NULL`, `config JSONB NOT NULL`, `started_at TIMESTAMPTZ`, `finished_at TIMESTAMPTZ`, `metadata JSONB NOT NULL DEFAULT '{}'`. *(Note: `metadata` must NEVER store unrevealed answers or Krillion answer text.)*
* **`match_players`:** `match_id UUID FK -> matches ON DELETE CASCADE`, `user_id UUID FK -> users ON DELETE CASCADE`, `rank INT NOT NULL`, `score INT NOT NULL`, `won BOOLEAN NOT NULL`, `stats JSONB NOT NULL DEFAULT '{}'` (e.g., guesses used, max depth, max streak), `PRIMARY KEY (match_id, user_id)`.
* **`user_game_stats`:** `user_id UUID FK`, `game_slug TEXT`, `games_played INT`, `wins INT`, `current_streak INT`, `best_streak INT`, `best_score INT`, `daily_streak INT`, `best_daily_streak INT`, `last_daily_date DATE NULL`, `extra JSONB NOT NULL DEFAULT '{}'`, `PRIMARY KEY (user_id, game_slug)`.
* **`daily_completions`:** `user_id UUID FK`, `game_slug TEXT`, `play_date DATE` (UTC), `match_id UUID FK`, `score INT`, `PRIMARY KEY (user_id, game_slug, play_date)`. Enforces one official daily run per UTC day per user.

### 6.2 Redis (Ephemeral Real-Time State & Pub/Sub)

All keys live under the `spiel:` prefix with explicit TTLs so crashed rooms expire automatically:

* `spiel:room:{code}` (Hash / JSON, TTL `SPIEL_ROOM_IDLE_TTL`): Room metadata (`host_id`, `status` = `lobby|playing|postmatch`, `selected_game`, `game_config`, `session_scores` map, `created_at`).
* `spiel:room:{code}:players` (Hash, TTL `SPIEL_ROOM_IDLE_TTL`): Seat state per `user_id` (`connected`, `spectating`, `ready`, `disconnected_at`).
* `spiel:room:{code}:match` (String/Bytes, TTL `SPIEL_ROOM_IDLE_TTL`): Serialized plugin match state checkpointed on each state transition.
* `spiel:room:{code}:events` (Pub/Sub channel): Real-time room broadcast bus decoupling room actors from WebSocket writer loops.

---

## 7. Room, Lobby & Solo Lifecycle

### Room Codes & Lobby Flow

* Creating a room generates a 4-character unambiguous uppercase code (excluding `0/O`, `1/I/L`, e.g., `K7QM`).
* **Persistent Multi-Game Lobby:**
* Inside one room, the host selects any registered game, adjusts its schema-driven settings, and clicks **Start Match**.
* After a match ends, players land on the **Match Summary & Session Scoreboard** (running points earned across all games played in that room). The host can hit **Play Again** or **Switch Game** without kicking anyone out.


* **Host Migration:** If the host leaves or exceeds the 60s reconnect grace period, host privileges automatically transfer to the longest-connected remaining player.
* **Disconnect & Reconnect:**
* Mid-match disconnect marks the player `reconnecting` for `SPIEL_RECONNECT_GRACE` (60s). Reconnecting immediately restores their seat and pushes a fresh `ViewForPlayer` snapshot.
* Exceeding grace triggers `OnPlayerDisconnect` (forfeits active turn/eliminates in turn-based games; freezes score in simultaneous games).


* **Late Joiners:** Joining a room while `status == 'playing'` places the user in `spectator` mode with live spoiler-free updates (`ViewForPlayer(state, uuid.Nil)`), automatically promoting them to an active player for the next match.

### Solo & Daily Mode

* Solo and Daily sessions run through the **exact same `game.Plugin` interface** (a single-player private room actor without a public room code), ensuring zero duplicated game logic and automatic stats/streak recording.

---

## 8. V1 Game Specifications

### 8.1 Wordle (`wordle`)

* **Core Rules:** Standard 5-letter English word, 6 guesses max. Two-pass exact evaluation (greens locked first, yellows capped strictly by remaining unmatched occurrences of each letter in the target word).
* **Modes:**
* *Solo Daily:* Deterministic UTC date seed (`YYYY-MM-DD` + secret salt), 1 run per day recorded in `daily_completions`.
* *Solo Unlimited:* Random non-repeating word per session.
* *Multiplayer Race (2-12 players):* Everyone solves the exact same hidden word simultaneously. Configurable round time cap (default `3m`, optional `none`).


* **Live Multiplayer Feed:** Players see opponents' real-time miniature 5x6 grids showing **only colored tiles** (green/yellow/gray), never letters, plus solved/failed badges.
* **Multiplayer Ranking:** Solved beats unsolved → fewest guesses → fastest solve duration (milliseconds).
* **Dataset:** Bundled curated answer list (~2,300 common 5-letter words) + expanded valid-guess dictionary (~12,000+ 5-letter words).

### 8.2 Krillion (`krillion`)

* **Core Rules:** A 7-prompt trivia dive where the goal is to submit a *valid* yet *obscure* answer for each prompt to descend deeper into the ocean.
* **Pacing:** Configurable per-prompt timing; default **3-second prompt preview** (input locked so everyone reads fairly) followed by a **25-second active timer**. One accepted answer locks in the round; invalid guesses show brief shake feedback so the player can retry until time expires.
* **Rarity Tiers & Depth Scoring:** Each valid answer in a prompt's static dataset carries a pre-scored familiarity tier (`1 point = 10 meters`, max `700 pts` / `7,000 m`):

| Tier | Points | Depth Added | Meaning |
| --- | --- | --- | --- |
| **Miss** | `0` | `+0 m` | No valid answer before timer expired |
| **Plankton** | `10` | `+100 m` | Most obvious, first-instinct answer |
| **Too Clever** | `15` | `+150 m` | Popular "go-to obscure" pick everyone thinks is clever |
| **Schooler** | `30` | `+300 m` | Common secondary answer |
| **Rare** | `60` | `+600 m` | Uncommon, thoughtful pick |
| **Deep Cut** | `85` | `+850 m` | Obscure, specific knowledge |
| **One in a Krillion** | `100` | `+1,000 m` | Deepest valid niche answer |

* **Normalization & Fuzzy Matching:**
* Lowercase, trim, collapse whitespace, strip diacritics/punctuation, optional leading article (`the`, `a`, `an`) stripping, plus explicit curated aliases per canonical entity.
* **Anti-Exploit Fuzzy Rules:** Tight Levenshtein tolerance (edit distance `<= 1` for answers `>= 6` chars, `<= 2` for `>= 11` chars) allowed on standard tiers, and **strictly tightened** (exact or alias match only, or edit distance `<= 1` on `>= 10` chars) on `Deep Cut` / `One in a Krillion` entries so typos or random strings never accidentally snap into 100-point answers.


* **Multiplayer Mode (2-12 players):**
* Simultaneous 7-prompt dive on identical prompts.
* **Collision Penalty:** When all players lock in (or timer expires), any two or more players who resolved to the **same canonical entity** receive a **50% collision penalty** (rounded down) and a `Collision` indicator on that round, rewarding players who out-think both the dataset *and* their friends.


* **Modes:** *Solo Daily* (7 prompts seeded by UTC date), *Solo Unlimited* (random non-repeating dive), and *Multiplayer Dive*.
* **STRICT ZERO-ANSWER-DISCLOSURE INVARIANT (MANDATORY):**
* Krillion **must never display, reveal, or expose valid answers, top-tier ("One in a Krillion") answers, answer pools, or other players' submitted answer strings** during a round, after a round, at match end, in match history, in share summaries, or in any HTTP/WebSocket payload.
* The client **only** receives: prompt text, timer state, each player's earned **tier name**, **points / depth**, and **collision boolean** (plus the individual player's *own* typed input echoed back only to themselves during/after submission).
* Prompts stay unspoiled forever so categories remain replayable across sessions and friends.


* **Dataset:** Static pre-built JSON packs (`datasets/krillion/`) containing curated open-ended prompts with pre-tiered canonical entries and aliases.

### 8.3 Word Bomb (`wordbomb`)

* **Core Rules:** High-pressure turn-based survival game. On your turn, a ticking bomb displays a 2- or 3-letter fragment (e.g., `STR`, `ION`, `QU`). Submit any valid English dictionary word containing that substring (case-insensitive) that has **not been used earlier in the match** before the fuse runs out.
* **Turn Mechanics & Escalation:**
* Configurable starting lives (default `3`, max `3`) and starting fuse duration (default `10s`, shrinking gradually down to a `3.5s` floor as turns progress).
* Typing emits live keystrokes (throttled ~10 Hz) to the room so everyone watches the active player panic in real time.
* **Bonus Life Bar:** Each player tracks a 21-letter alphabet checklist (`A-Z` excluding `Q, V, X, Y, Z`, configurable to full 26). Every letter used in accepted answers lights up; clearing the entire set restores `+1` life (up to max) and resets the checklist.
* **Fragment Fairness:** Fragments are drawn from a startup-precomputed index guaranteeing at least `min_candidates` (default `50` easy / `20` normal / `8` hard) unused valid words remain in the dictionary. If a player fails a turn, the bomb explodes (`-1` life) and a fresh fragment is dealt to the next player.


* **Modes:**
* *Solo Survival:* Continuous solo play tracking total words survived, fastest average solve, and max streak.
* *Multiplayer (2-8 players):* Turn-based elimination; last player with `>= 1` life wins.


* **Dataset:** Bundled comprehensive English word list (e.g., ENABLE / SCOWL-derived, ~100k-170k lowercase alphabetic words, pre-indexed by 2- and 3-letter substrings at startup).

### 8.4 Higher / Lower (`higherlower`)

* **Core Rules:** Compare two entities on a numeric attribute (e.g., country population, mountain elevation, movie release year, city population, animal top speed, landmark height). Item A's value is shown; predict whether Item B's value is **Higher** or **Lower** (exact ties always count as correct).
* **Modes:**
* *Solo Endless:* Chain consecutive correct guesses until first miss; tracks personal best and category streaks.
* *Multiplayer: Showdown (default):* 10 simultaneous timed rounds (default `10s` per pair) on identical pairs. Scoring: `100` base points for correct pick + up to `50` speed bonus; highest total after 10 rounds wins.
* *Multiplayer: Elimination:* Simultaneous timed rounds where a wrong answer or timeout knocks you out; continues until 1 survivor remains (if everyone misses on the same round, all remaining players survive into a sudden-death next round).


* **Category Selection:** Lobby allows choosing `Mixed` (all decks) or a specific deck (e.g., `World Cities`, `Countries`, `Peaks & Geography`, `Cinema`, `Science & Space`).
* **Dataset:** Static pre-built JSON packs (`datasets/higherlower/`) containing item names, optional short subtitle/context (e.g., country code or director), numeric value, display unit, and source tag.

---

## 9. HTTP & WebSocket API Contract

### REST Endpoints

| Method | Path | Auth | Behavior |
| --- | --- | --- | --- |
| `POST` | `/api/auth/login` | Public | `{ username, password }` → sets session cookie, returns `{ user }` |
| `POST` | `/api/auth/logout` | Auth | Revokes session, clears cookie (`204`) |
| `GET` | `/api/auth/me` | Auth | Returns `{ id, username, display_name, avatar_color, role }` |
| `GET` | `/api/games` | Auth | Lists registered game plugins (`Meta()` + `ConfigSchema()`) |
| `GET` | `/api/stats/me` | Auth | Per-game personal stats, streaks, daily completion flags, recent matches |
| `GET` | `/api/leaderboard/{slug}` | Auth | Private group leaderboard among registered friends for a game |
| `POST` | `/api/rooms` | Auth | Creates a persistent multiplayer room → `{ code }` |
| `GET` | `/api/rooms/{code}` | Auth | Validates room existence and returns lobby preview |
| `POST` | `/api/solo/{slug}` | Auth | Starts a solo or daily match (`{ mode, config }`) → `{ session_id }` |
| `GET` | `/healthz` | Public | Returns `200 OK` if PostgreSQL and Redis pings succeed (`503` otherwise) |

### WebSocket Protocol (`GET /ws?room={code}` or `GET /ws?solo={session_id}`)

JSON envelope with strict type routing and server timestamps for client timer drift compensation:

* **Client → Server:**
* `lobby.select_game` (`{ game_slug, config }`): host only
* `lobby.start`: host only
* `lobby.kick` (`{ user_id }`): host only
* `game.action` (`{ type, payload }`): forwarded verbatim to active `Plugin.HandleAction`
* `ping` (`{ client_ts }`): clock-offset sync for accurate countdown rings


* **Server → Client:**
* `room.snapshot`: full lobby state, player list, session scoreboard, active game slug
* `game.state`: personalized `ViewForPlayer` projection + `server_now_ms`
* `game.event`: transient feedback cue (`invalid_word`, `collision`, `bomb_boom`, `streak_up`)
* `match.finished`: final rankings, session scoreboard delta, updated personal streak
* `error` (`{ code, message }`)



---

## 10. UI / UX & Visual Aesthetic Direction

Embedded directly into the binary (`go:embed`, semantic HTML5, modern CSS custom properties, vanilla ES modules, zero bundler, fast cold load on mobile networks).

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
| **Word Bomb** *(Arcade Pyrotechnics)* | Kinetic dark volcanic canvas (`#110F15`), pulsing glowing syllable core wrapped in a smooth SVG countdown fuse ring that shifts amber → crimson with a subtle heartbeat scale below 3 seconds, live keystroke mirror strip, and a glowing 21-letter bonus progress ribbon. |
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
    command: ["redis-server", "--save", "", "--appendonly", "no", "--maxmemory", "128mb", "--maxmemory-policy", "allkeys-lru"]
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

### Build & Run (Standalone Binary)

```bash
docker compose up -d postgres redis
CGO_ENABLED=0 go build -o spiel ./cmd/spiel
./spiel user add --username admin --display-name "Admin" --admin
./spiel serve

```

### Production Reverse Proxy Requirements

* Upgrade WebSocket connections on `/ws` (`Upgrade`, `Connection: upgrade`, `proxy_http_version 1.1`).
* Set long read/send timeouts on `/ws` (e.g., `3600s`) paired with server-side WebSocket ping/pong keepalives every `25s`.
* Terminate TLS at the proxy, forward `X-Real-IP` (or configured `SPIEL_REAL_IP_HEADER`), and keep `SPIEL_SECURE_COOKIES=true` and `SPIEL_TRUST_PROXY=true`.

---

## 12. V1 Verification Checklist

* [ ] **Modularity Audit:** Confirm zero imports of `internal/games/*` inside `internal/room`, `internal/ws`, `internal/api`, or `internal/stats`; verify a dummy stub plugin can be added and launched without modifying core logic.
* [ ] **Private Auth & WS Security:** Confirm unauthenticated requests to `/api/*` and `/ws` return `401`, cross-origin WebSocket upgrade attempts are rejected (`403`), and login rate limiting engages on repeated failures.
* [ ] **Krillion Zero-Answer-Leak Test:** Inspect every HTTP response, WebSocket frame, DOM node, and PostgreSQL `matches` row during and after solo and multiplayer Krillion runs; verify **zero** valid answer pools, optimal answers, or other players' answer text ever appear anywhere.
* [ ] **Krillion Collision & Fuzzy Guard:** Verify two players submitting aliases of the same canonical entity trigger the 50% collision penalty, and confirm noisy/nonsense strings cannot fuzzy-match into `Deep Cut` or `One in a Krillion` tiers.
* [ ] **Wordle Exact Evaluation & Spoiler-Free Race:** Verify duplicate-letter edge cases (e.g., guessing `SPEED` against `ABIDE` or `CREEP`) match canonical two-pass rules, and confirm opponent WebSocket payloads never contain guessed letters.
* [ ] **Word Bomb Determinism & Fairness:** Verify used words cannot be replayed, fragments always have available dictionary candidates, fuse timeouts deduct a life cleanly, and clearing the letter tracker awards `+1` life up to max.
* [ ] **Higher/Lower Tie & Modes:** Verify exact numeric ties count as correct, Showdown scores speed + accuracy across 10 rounds, and Elimination handles simultaneous final-round misses gracefully.
* [ ] **Reconnect & Host Migration:** Drop a player's connection mid-match, reconnect within 60s, and verify full state restoration; drop the host past 60s and verify clean host promotion.
* [ ] **Mobile & Desktop Ergonomics:** Verify all four games play cleanly on a 375x667 mobile viewport with soft keyboard open (no clipped prompts/timers) and scale cleanly on 1440p desktop viewports.

---