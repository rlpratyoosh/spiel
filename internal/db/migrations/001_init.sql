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
