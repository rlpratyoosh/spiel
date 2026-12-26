//go:build e2e

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/db"
)

const defaultTestDatabaseURL = "postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable"

func testDatabaseURL() string {
	if v := os.Getenv("SPIEL_TEST_DATABASE_URL"); v != "" {
		return v
	}
	return defaultTestDatabaseURL
}

func buildSpielBinary(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	binPath := filepath.Join(t.TempDir(), "spiel")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, "./cmd/spiel")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build ./cmd/spiel failed: %v\n%s", err, out)
	}
	return binPath
}

func runCLI(t *testing.T, binPath string, stdin string, env []string, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), env...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("failed to run %v: %v", args, err)
	return -1, "", ""
}

func TestCLI_UserNonTTYFailsFast(t *testing.T) {
	binPath := buildSpielBinary(t)
	env := []string{
		"SPIEL_DATABASE_URL=" + testDatabaseURL(),
	}

	for _, args := range [][]string{
		{"user", "add", "--username", "nonttyuser"},
		{"user", "passwd", "--username", "nonttyuser"},
	} {
		t.Run(strings.Join(args[:2], "_"), func(t *testing.T) {
			code, _, stderr := runCLI(t, binPath, "secretpass\n", env, args...)
			if code == 0 {
				t.Fatalf("expected non-zero exit code for non-TTY %v, got 0", args)
			}
			lower := strings.ToLower(stderr)
			if strings.Contains(lower, "not yet implemented") {
				t.Fatalf("CLI stub not yet implemented for %v: %q", args, stderr)
			}
			if !strings.Contains(lower, "tty") && !strings.Contains(lower, "terminal") {
				t.Errorf("expected TTY/terminal error message in stderr for %v, got %q", args, stderr)
			}
		})
	}
}

func TestCLI_UserListAndDelete(t *testing.T) {
	binPath := buildSpielBinary(t)
	dsn := testDatabaseURL()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, dsn, 2)
	if err != nil {
		if errors.Is(err, db.ErrNotImplemented) {
			t.Fatalf("db.Open is not implemented: %v", err)
		}
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to connect to postgres: %v", err)
		}
		t.Skipf("postgres unavailable: %v", err)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("db.Migrate failed: %v", err)
	}

	username := "cli_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	userID := uuid.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO users (id, username, display_name, avatar_color, password_hash, role)
		VALUES ($1, $2, $3, '#2563eb', 'hash', 'user')`,
		userID, username, "CLI Test User")
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM users WHERE id = $1`, userID)
	})

	env := []string{
		"SPIEL_DATABASE_URL=" + dsn,
	}
	if redisURL := os.Getenv("SPIEL_TEST_REDIS_URL"); redisURL != "" {
		env = append(env, "SPIEL_REDIS_URL="+redisURL)
	}

	code, stdout, stderr := runCLI(t, binPath, "", env, "user", "list")
	if code != 0 {
		t.Fatalf("spiel user list exited %d: stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, username) {
		t.Errorf("expected spiel user list stdout to contain %q, got %q", username, stdout)
	}

	code, _, stderr = runCLI(t, binPath, "", env, "user", "delete", "--username", username)
	if code != 0 {
		t.Fatalf("spiel user delete exited %d: stderr=%q", code, stderr)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE id = $1`, userID).Scan(&count); err != nil {
		t.Fatalf("verify deletion: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected user %s to be deleted, found %d rows", username, count)
	}
}
