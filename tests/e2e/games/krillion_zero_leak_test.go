//go:build e2e

package games_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"spiel/internal/db"
	"spiel/internal/redisstore"
)

const (
	defaultE2EDatabaseURL = "postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable"
	defaultE2ERedisURL    = "redis://127.0.0.1:6379/15"
)

func e2eRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	full := filepath.Join(e2eRepoRoot(t), rel)
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("missing %s: %v", rel, err)
	}
	return string(data)
}

func requireTokens(t *testing.T, rel, src string, tokens []string) {
	t.Helper()
	for _, tok := range tokens {
		if !strings.Contains(src, tok) {
			t.Errorf("%s missing expected contract token %q", rel, tok)
		}
	}
}

func requireStructJSONTagsAbsent(t *testing.T, rel string, forbiddenTags []string) {
	t.Helper()
	full := filepath.Join(e2eRepoRoot(t), rel)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, full, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		field, ok := n.(*ast.Field)
		if !ok || field.Tag == nil {
			return true
		}
		tag := strings.Trim(field.Tag.Value, "`")
		for _, forbidden := range forbiddenTags {
			if strings.Contains(tag, `json:"`+forbidden+`"`) || strings.Contains(tag, `json:"`+forbidden+`,`) {
				t.Errorf("%s exposes forbidden json tag %q in field tag %q", rel, forbidden, tag)
			}
		}
		return true
	})
}

func checkServicesReady(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("SPIEL_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = defaultE2EDatabaseURL
	}
	redisURL := os.Getenv("SPIEL_TEST_REDIS_URL")
	if redisURL == "" {
		redisURL = defaultE2ERedisURL
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, dsn, 2)
	if err != nil {
		if errors.Is(err, db.ErrNotImplemented) {
			t.Errorf("db.Open is not implemented: %v", err)
		} else if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("postgres unavailable with SPIEL_TEST_REQUIRE_SERVICES=1: %v", err)
		} else {
			t.Logf("postgres unavailable (non-strict): %v", err)
		}
	} else {
		defer pool.Close()
		if err := db.Migrate(ctx, pool); err != nil {
			t.Errorf("db.Migrate failed: %v", err)
		}
	}

	rc, err := redisstore.Open(ctx, redisURL)
	if err != nil {
		if errors.Is(err, redisstore.ErrNotImplemented) {
			t.Errorf("redisstore.Open is not implemented: %v", err)
		} else if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("redis unavailable with SPIEL_TEST_REQUIRE_SERVICES=1: %v", err)
		} else {
			t.Logf("redis unavailable (non-strict): %v", err)
		}
		return
	}
	defer rc.Close()
	if err := rc.Ping(ctx); err != nil {
		if errors.Is(err, redisstore.ErrNotImplemented) {
			t.Errorf("redisstore.Ping is not implemented: %v", err)
		} else if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("redis ping failed with SPIEL_TEST_REQUIRE_SERVICES=1: %v", err)
		}
	}
}

type krillionTestPack struct {
	Prompts []struct {
		ID      string `json:"id"`
		Entries []struct {
			CanonicalID string   `json:"canonical_id"`
			Canonical   string   `json:"canonical"`
			Aliases     []string `json:"aliases"`
			Tier        string   `json:"tier"`
		} `json:"entries"`
	} `json:"prompts"`
}

func loadKrillionSecrets(t *testing.T) []string {
	t.Helper()
	raw := readRepoFile(t, "tests/testdata/krillion/pack.json")
	var pack krillionTestPack
	if err := json.Unmarshal([]byte(raw), &pack); err != nil {
		t.Fatalf("unmarshal krillion fixture: %v", err)
	}
	var secrets []string
	for _, p := range pack.Prompts {
		for _, e := range p.Entries {
			secrets = append(secrets, e.CanonicalID, e.Canonical)
			secrets = append(secrets, e.Aliases...)
		}
	}
	if len(secrets) == 0 {
		t.Fatal("expected non-empty krillion fixture secrets")
	}
	return secrets
}

func TestKrillionE2E_ZeroAnswerLeakAndCollision(t *testing.T) {
	secrets := loadKrillionSecrets(t)
	checkServicesReady(t)

	viewRel := "internal/games/krillion/view.go"
	viewSrc := readRepoFile(t, viewRel)
	forbiddenViewTags := []string{
		"canonical_id",
		"canonical",
		"aliases",
		"answer_pool",
		"answers",
		"entries",
		"valid_answer",
		"seed",
		"current_match_seed",
	}
	requireStructJSONTagsAbsent(t, viewRel, forbiddenViewTags)

	pluginRel := "internal/games/krillion/plugin.go"
	pluginSrc := readRepoFile(t, pluginRel)
	requireTokens(t, pluginRel, pluginSrc, []string{
		"ViewForPlayer",
		"MatchResult",
		"invalid_answer",
		"rate_limited",
		"collision",
		"ModeDaily",
		"SeenIDs",
		"UsedIDs",
		"350",
	})

	lowerView := strings.ToLower(viewSrc)
	for _, secret := range secrets {
		if len(secret) >= 5 && strings.Contains(lowerView, strings.ToLower(secret)) {
			t.Errorf("%s contains fixture answer secret %q", viewRel, secret)
		}
	}

	statsRel := "internal/api/stats_handlers.go"
	statsSrc := readRepoFile(t, statsRel)
	requireStructJSONTagsAbsent(t, statsRel, []string{"seed", "current_match_seed", "canonical_id", "aliases", "answer_pool"})
	requireTokens(t, statsRel, statsSrc, []string{"/api/stats/me", "/api/leaderboard/"})

	soloRel := "internal/room/solo.go"
	soloSrc := readRepoFile(t, soloRel)
	requireTokens(t, soloRel, soloSrc, []string{"daily_already_completed", "daily_abandoned", "resumed"})

	webRel := "web/games/krillion/game.js"
	webSrc := readRepoFile(t, webRel)
	requireTokens(t, webRel, webSrc, []string{"krillion", "mount", "theme-krillion"})
	for _, forbidden := range []string{"canonical_id", "answer_pool", "valid_answers"} {
		if strings.Contains(strings.ToLower(webSrc), forbidden) {
			t.Errorf("%s references forbidden disclosure identifier %q", webRel, forbidden)
		}
	}
}
