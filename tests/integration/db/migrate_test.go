//go:build integration

package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/internal/db"
)

const defaultTestDatabaseURL = "postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable"

func testDatabaseURL() string {
	if v := os.Getenv("SPIEL_TEST_DATABASE_URL"); v != "" {
		return v
	}
	return defaultTestDatabaseURL
}

func openIsolatedSchema(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dsn := testDatabaseURL()
	adminPool, err := db.Open(ctx, dsn, 2)
	if err != nil {
		if errors.Is(err, db.ErrNotImplemented) {
			t.Fatalf("db.Open is not implemented: %v", err)
		}
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to connect to postgres: %v", err)
		}
		t.Skipf("postgres unavailable: %v", err)
	}

	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		adminPool.Close()
		t.Fatalf("rand.Read: %v", err)
	}
	schema := "spiel_test_" + hex.EncodeToString(raw[:])

	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}

	u, err := url.Parse(dsn)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("parse dsn: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	pool, err := db.Open(ctx, u.String(), 5)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("db.Open with search_path: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		adminPool.Close()
	})
	return pool
}

func TestMigrate_Idempotent(t *testing.T) {
	pool := openIsolatedSchema(t)
	ctx := context.Background()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("first Migrate failed: %v", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}

	expectedTables := []string{
		"schema_migrations",
		"users",
		"sessions",
		"matches",
		"match_players",
		"user_game_stats",
		"daily_completions",
	}
	for _, tbl := range expectedTables {
		var exists bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = current_schema() AND table_name = $1
			)`, tbl).Scan(&exists)
		if err != nil {
			t.Fatalf("check table %s: %v", tbl, err)
		}
		if !exists {
			t.Errorf("expected table %s to exist after Migrate", tbl)
		}
	}

	expectedIndexes := []string{
		"idx_sessions_expires_at",
		"idx_matches_game_started",
		"idx_matches_room_code",
		"idx_match_players_user_id",
	}
	for _, idx := range expectedIndexes {
		var exists bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_indexes
				WHERE schemaname = current_schema() AND indexname = $1
			)`, idx).Scan(&exists)
		if err != nil {
			t.Fatalf("check index %s: %v", idx, err)
		}
		if !exists {
			t.Errorf("expected index %s to exist after Migrate", idx)
		}
	}

	var versions []string
	rows, err := pool.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scan version: %v", err)
		}
		versions = append(versions, v)
	}
	if len(versions) == 0 {
		t.Fatal("expected at least one recorded migration version")
	}
}

func TestMigrate_ConstraintsAndCascades(t *testing.T) {
	pool := openIsolatedSchema(t)
	ctx := context.Background()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	badUsers := []struct {
		name        string
		username    string
		displayName string
		role        string
	}{
		{"short username", "a", "Alice", "user"},
		{"uppercase username", "Alice", "Alice", "user"},
		{"space in username", "bad name", "Alice", "user"},
		{"empty display name", "alice1", "", "user"},
		{"display name too long", "alice2", strings.Repeat("x", 65), "user"},
		{"invalid role", "alice3", "Alice", "superadmin"},
	}
	for _, tc := range badUsers {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, `
				INSERT INTO users (id, username, display_name, avatar_color, password_hash, role)
				VALUES ($1, $2, $3, '#2563eb', 'hash', $4)`,
				uuid.New(), tc.username, tc.displayName, tc.role)
			if err == nil {
				t.Fatalf("expected constraint error for %s, got nil", tc.name)
			}
		})
	}

	userID := uuid.New()
	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, username, display_name, avatar_color, password_hash, role)
		VALUES ($1, 'alice_1.ok-2', $2, '#2563eb', 'hash', 'user')`,
		userID, strings.Repeat("a", 64))
	if err != nil {
		t.Fatalf("valid user insert failed: %v", err)
	}

	badMatches := []struct {
		name   string
		mode   string
		status string
	}{
		{"invalid mode", "ranked", "in_progress"},
		{"invalid status", "solo", "cancelled"},
	}
	for _, tc := range badMatches {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, `
				INSERT INTO matches (id, game_slug, mode, status, seed, config)
				VALUES ($1, 'g', $2, $3, 1, '{}')`,
				uuid.New(), tc.mode, tc.status)
			if err == nil {
				t.Fatalf("expected constraint error for %s, got nil", tc.name)
			}
		})
	}

	matchID := uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO matches (id, game_slug, mode, status, seed, config)
		VALUES ($1, 'g', 'daily', 'in_progress', 42, '{}')`, matchID)
	if err != nil {
		t.Fatalf("valid match insert failed: %v", err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO daily_completions (user_id, game_slug, play_date, match_id, status)
		VALUES ($1, 'g', '2026-12-26', $2, 'skipped')`, userID, matchID)
	if err == nil {
		t.Fatal("expected constraint error for invalid daily_completions status")
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, NOW() + interval '1 hour')`, []byte("0123456789abcdef0123456789abcdef"), userID)
	if err != nil {
		t.Fatalf("insert session: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO match_players (match_id, user_id, rank, score, won, stats)
		VALUES ($1, $2, 1, 100, true, '{}')`, matchID, userID)
	if err != nil {
		t.Fatalf("insert match_players: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO user_game_stats (user_id, game_slug, games_played, wins)
		VALUES ($1, 'g', 1, 1)`, userID)
	if err != nil {
		t.Fatalf("insert user_game_stats: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO daily_completions (user_id, game_slug, play_date, match_id, status)
		VALUES ($1, 'g', '2026-12-26', $2, 'in_progress')`, userID, matchID)
	if err != nil {
		t.Fatalf("insert daily_completions: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	for _, tbl := range []string{"sessions", "match_players", "user_game_stats", "daily_completions"} {
		var count int
		if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE user_id = $1`, tbl), userID).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if count != 0 {
			t.Errorf("expected ON DELETE CASCADE to clear %s, found %d rows", tbl, count)
		}
	}
}
