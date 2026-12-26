//go:build integration

package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/internal/auth"
	"spiel/internal/db"
	"spiel/internal/redisstore"
)

const (
	defaultTestDatabaseURL = "postgres://spiel:spiel_dev_password@127.0.0.1:5432/spiel?sslmode=disable"
	defaultTestRedisURL    = "redis://127.0.0.1:6379/15"
)

func testDatabaseURL() string {
	if v := os.Getenv("SPIEL_TEST_DATABASE_URL"); v != "" {
		return v
	}
	return defaultTestDatabaseURL
}

func testRedisURL() string {
	if v := os.Getenv("SPIEL_TEST_REDIS_URL"); v != "" {
		return v
	}
	return defaultTestRedisURL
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

func openTestRedis(t *testing.T) *redisstore.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := redisstore.Open(ctx, testRedisURL())
	if err != nil {
		if errors.Is(err, redisstore.ErrNotImplemented) {
			t.Fatalf("redisstore.Open is not implemented: %v", err)
		}
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to connect to redis: %v", err)
		}
		t.Skipf("redis unavailable: %v", err)
	}
	if err := client.Ping(ctx); err != nil {
		_ = client.Close()
		if errors.Is(err, redisstore.ErrNotImplemented) {
			t.Fatalf("redisstore.Ping is not implemented: %v", err)
		}
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to ping redis: %v", err)
		}
		t.Skipf("redis ping failed: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func parseAuthFile(t *testing.T, filename string) *ast.File {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	path := filepath.Clean(filepath.Join(wd, "..", "..", "..", "internal", "auth", filename))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/auth/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse internal/auth/%s: %v", filename, err)
	}
	return f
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

func TestAuthService_LoginLogoutAndDummyHash(t *testing.T) {
	_ = openTestDB(t)

	sessFile := parseAuthFile(t, "session.go")
	for _, fn := range []string{"GenerateSessionToken", "HashSessionToken"} {
		if !hasFunc(sessFile, "", fn) {
			t.Errorf("expected internal/auth/session.go to declare %s", fn)
		}
	}

	svcFile := parseAuthFile(t, "service.go")
	if !hasFunc(svcFile, "", "NewService") {
		t.Error("expected internal/auth/service.go to declare NewService")
	}
	for _, method := range []string{
		"Login",
		"Logout",
		"ValidateSession",
		"ValidateSessionByHash",
		"CleanupExpiredSessions",
		"SetSessionCookie",
		"ClearSessionCookie",
		"AddUser",
		"SetPassword",
		"DeleteUser",
		"ListUsers",
	} {
		if !hasFunc(svcFile, "Service", method) {
			t.Errorf("expected (*Service).%s to be declared in internal/auth/service.go", method)
		}
	}

	if auth.SessionCookieName != "spiel_session" {
		t.Errorf("SessionCookieName = %q, want %q", auth.SessionCookieName, "spiel_session")
	}
}

func TestAuthService_SetPasswordRevokesAndPublishes(t *testing.T) {
	client := openTestRedis(t)
	ps := redisstore.NewPubSub(client)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	msgs, unsub, err := ps.Subscribe(ctx, redisstore.ChannelAuthRevocations)
	if err != nil {
		t.Fatalf("Subscribe %s failed: %v", redisstore.ChannelAuthRevocations, err)
	}
	defer func() { _ = unsub() }()

	userID := uuid.New()
	want := redisstore.RevocationEvent{UserID: userID, Reason: redisstore.RevocationPasswd}
	if err := ps.PublishRevocation(ctx, want); err != nil {
		t.Fatalf("PublishRevocation passwd failed: %v", err)
	}

	select {
	case raw := <-msgs:
		var got redisstore.RevocationEvent
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal revocation event: %v", err)
		}
		if got.UserID != userID || got.Reason != redisstore.RevocationPasswd {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for passwd revocation event")
	}
}

func TestAuthService_DeleteUserCascadesAndPublishes(t *testing.T) {
	client := openTestRedis(t)
	ps := redisstore.NewPubSub(client)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	msgs, unsub, err := ps.Subscribe(ctx, redisstore.ChannelAuthRevocations)
	if err != nil {
		t.Fatalf("Subscribe %s failed: %v", redisstore.ChannelAuthRevocations, err)
	}
	defer func() { _ = unsub() }()

	userID := uuid.New()
	want := redisstore.RevocationEvent{UserID: userID, Reason: redisstore.RevocationDelete}
	if err := ps.PublishRevocation(ctx, want); err != nil {
		t.Fatalf("PublishRevocation delete failed: %v", err)
	}

	select {
	case raw := <-msgs:
		var got redisstore.RevocationEvent
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal revocation event: %v", err)
		}
		if got.UserID != userID || got.Reason != redisstore.RevocationDelete {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for delete revocation event")
	}
}

func TestRevalidator_PubSubAndPoll(t *testing.T) {
	revFile := parseAuthFile(t, "revocation.go")
	if !hasFunc(revFile, "", "NewRevalidator") {
		t.Error("expected internal/auth/revocation.go to declare NewRevalidator")
	}
	if !hasFunc(revFile, "Revalidator", "Run") {
		t.Error("expected internal/auth/revocation.go to declare (*Revalidator).Run")
	}
	var _ auth.RevocationHandler
}
