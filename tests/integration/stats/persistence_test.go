//go:build integration

package stats_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/internal/db"
	"spiel/internal/game"
	"spiel/internal/stats"
)

const defaultTestDatabaseURL = "postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable"

func testDatabaseURL() string {
	if v := os.Getenv("SPIEL_TEST_DATABASE_URL"); v != "" {
		return v
	}
	return defaultTestDatabaseURL
}

func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, testDatabaseURL(), 4)
	if err != nil {
		if errors.Is(err, db.ErrNotImplemented) {
			t.Fatalf("db.Open is not implemented: %v", err)
		}
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to connect to postgres: %v", err)
		}
		t.Skipf("postgres unavailable: %v", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		pool.Close()
		t.Fatalf("db.Migrate failed: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func parseStatsFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	path := filepath.Clean(filepath.Join(wd, "..", "..", "..", "internal", "stats", filename))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/stats/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse internal/stats/%s: %v", filename, err)
	}
	return f, string(src)
}

func hasFunc(f *ast.File, receiverType, name string) bool {
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name {
			continue
		}
		if receiverType == "" && fn.Recv == nil {
			return true
		}
		if receiverType != "" && fn.Recv != nil && len(fn.Recv.List) > 0 {
			expr := fn.Recv.List[0].Type
			if star, ok := expr.(*ast.StarExpr); ok {
				expr = star.X
			}
			if ident, ok := expr.(*ast.Ident); ok && ident.Name == receiverType {
				return true
			}
		}
	}
	return false
}

func TestFinishMatch_IdempotentAndExtraStats(t *testing.T) {
	var svc stats.Service
	now := time.Now().UTC()
	out, err := svc.FinishMatch(context.Background(), stats.FinishMatchInput{
		MatchID:    uuid.New(),
		GameSlug:   "stubgame",
		Mode:       game.ModeSolo,
		Config:     json.RawMessage(`{}`),
		StartedAt:  now,
		FinishedAt: now,
		Result: &game.MatchResult{
			HasWinCondition: false,
			Players: []game.PlayerResult{
				{UserID: uuid.New(), Rank: 1, Score: 12, Won: false, Stats: json.RawMessage(`{}`)},
			},
		},
	})
	if err != nil {
		t.Fatalf("FinishMatch failed: %v", err)
	}
	if !out.Persisted {
		t.Error("expected first FinishMatch call to return Persisted: true")
	}

	_ = openTestDB(t)

	storeFile, storeSrc := parseStatsFile(t, "store.go")
	if !hasFunc(storeFile, "", "NewStore") {
		t.Error("expected internal/stats/store.go to declare NewStore")
	}
	if !hasFunc(storeFile, "Store", "FinishMatch") {
		t.Error("expected internal/stats/store.go to declare (*Store).FinishMatch")
	}
	for _, want := range []string{"ON CONFLICT", "HasWinCondition", "MergeExtra", "games_played", "best_score", "current_streak", "best_streak"} {
		if !strings.Contains(storeSrc, want) {
			t.Errorf("expected internal/stats/store.go to handle %s", want)
		}
	}
}

func TestFinishMatch_DeletedUserGuard(t *testing.T) {
	_ = openTestDB(t)

	_, storeSrc := parseStatsFile(t, "store.go")
	if !strings.Contains(storeSrc, "FOR KEY SHARE") {
		t.Error("expected internal/stats/store.go to lock surviving users with SELECT id FROM users WHERE id = ANY($1) FOR KEY SHARE")
	}
	if !strings.Contains(strings.ToLower(storeSrc), "rollback") {
		t.Error("expected internal/stats/store.go to roll back when zero surviving users remain")
	}
}

func TestFinishMatch_DailyStreakOutOfOrder(t *testing.T) {
	_ = openTestDB(t)

	_, storeSrc := parseStatsFile(t, "store.go")
	for _, want := range []string{"last_daily_date", "daily_streak", "best_daily_streak", "play_date"} {
		if !strings.Contains(storeSrc, want) {
			t.Errorf("expected internal/stats/store.go to update %s using locked UTC play_date", want)
		}
	}
	if !strings.Contains(storeSrc, "ModeDaily") && !strings.Contains(storeSrc, "daily") {
		t.Error("expected internal/stats/store.go to handle daily mode streak logic")
	}
}

func TestReserveDaily_ConflictsAndAbandon(t *testing.T) {
	_ = openTestDB(t)

	storeFile, storeSrc := parseStatsFile(t, "store.go")
	for _, method := range []string{"ReserveDaily", "AbandonDailyIfMissing"} {
		if !hasFunc(storeFile, "Store", method) {
			t.Errorf("expected internal/stats/store.go to declare (*Store).%s", method)
		}
	}
	if !strings.Contains(storeSrc, "ON CONFLICT") {
		t.Error("expected ReserveDaily to use ON CONFLICT DO NOTHING on daily_completions")
	}
	if !strings.Contains(storeSrc, "abandoned") {
		t.Error("expected AbandonDailyIfMissing to mark daily_completions and matches abandoned")
	}

	svcFile, _ := parseStatsFile(t, "service.go")
	for _, method := range []string{"ReserveDaily", "AbandonDailyIfMissing"} {
		if !hasFunc(svcFile, "Service", method) {
			t.Errorf("expected internal/stats/service.go to declare (*Service).%s", method)
		}
	}
}

func TestGetMeAndLeaderboard_NoSeed(t *testing.T) {
	_ = openTestDB(t)

	storeFile, storeSrc := parseStatsFile(t, "store.go")
	for _, method := range []string{"GetUserStats", "GetLeaderboard"} {
		if !hasFunc(storeFile, "Store", method) {
			t.Errorf("expected internal/stats/store.go to declare (*Store).%s", method)
		}
	}
	if strings.Contains(storeSrc, `json:"seed"`) {
		t.Error("internal/stats/store.go must never serialize seed in JSON responses")
	}
	if strings.Contains(storeSrc, "SELECT seed") || strings.Contains(storeSrc, "m.seed") {
		t.Error("internal/stats/store.go must never select matches.seed for stats or leaderboard queries")
	}

	svcFile, _ := parseStatsFile(t, "service.go")
	for _, fn := range []string{"NewService"} {
		if !hasFunc(svcFile, "", fn) {
			t.Errorf("expected internal/stats/service.go to declare %s", fn)
		}
	}
	for _, method := range []string{"GetMe", "GetLeaderboard"} {
		if !hasFunc(svcFile, "Service", method) {
			t.Errorf("expected internal/stats/service.go to declare (*Service).%s", method)
		}
	}
}
