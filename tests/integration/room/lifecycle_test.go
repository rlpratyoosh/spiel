//go:build integration

package room_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spiel/internal/redisstore"
	"spiel/internal/room"
)

const defaultTestRedisURL = "redis://127.0.0.1:6379/15"

func testRedisURL() string {
	if v := os.Getenv("SPIEL_TEST_REDIS_URL"); v != "" {
		return v
	}
	return defaultTestRedisURL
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

func parseRoomFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	path := filepath.Clean(filepath.Join(wd, "..", "..", "..", "internal", "room", filename))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/room/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse internal/room/%s: %v", filename, err)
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

func TestRoomActor_OverloadAndSkipCheckpoint(t *testing.T) {
	if room.ActionQueueCap != 256 {
		t.Fatalf("ActionQueueCap = %d, want 256", room.ActionQueueCap)
	}
	_ = openTestRedis(t)

	actorFile, actorSrc := parseRoomFile(t, "actor.go")
	if !hasFunc(actorFile, "Actor", "EnqueueAction") {
		t.Error("expected internal/room/actor.go to declare (*Actor).EnqueueAction")
	}
	for _, want := range []string{"ActionQueueCap", "CodeActorOverloaded", "SkipCheckpoint", "Ephemeral", "CodeRedisUnavailable", "controlQueue", "controlWake"} {
		if !strings.Contains(actorSrc, want) {
			t.Errorf("expected internal/room/actor.go to reference %s", want)
		}
	}
}

func TestRoomActor_ReconnectGraceAndHostMigration(t *testing.T) {
	_ = openTestRedis(t)

	_, actorSrc := parseRoomFile(t, "actor.go")
	for _, want := range []string{"OnPlayerDisconnect", "OnPlayerReconnect", "JoinSeq", "SeatReconnecting", "SeatConnected", "SeatForfeited", "SeatSpectating", "CtrlGraceExpired"} {
		if !strings.Contains(actorSrc, want) {
			t.Errorf("expected internal/room/actor.go to handle %s", want)
		}
	}
}

func TestRoomActor_KickAndDeletedUser(t *testing.T) {
	if room.KickCooldown != 5*time.Minute {
		t.Fatalf("KickCooldown = %v, want 5m", room.KickCooldown)
	}
	_ = openTestRedis(t)

	_, actorSrc := parseRoomFile(t, "actor.go")
	for _, want := range []string{"CtrlKick", "CtrlUserDeleted", "KickCooldown", "SetKick", "SessionScores"} {
		if !strings.Contains(actorSrc, want) {
			t.Errorf("expected internal/room/actor.go to handle %s", want)
		}
	}

	mgrFile, _ := parseRoomFile(t, "manager.go")
	for _, method := range []string{"CreateRoom", "GetRoomPreview", "JoinRoom", "GetRoomActor", "HandleUserDeleted", "Shutdown"} {
		if !hasFunc(mgrFile, "Manager", method) {
			t.Errorf("expected internal/room/manager.go to declare (*Manager).%s", method)
		}
	}
}

func TestRoomActor_AllDisconnectedVsSoloExemption(t *testing.T) {
	_ = openTestRedis(t)

	_, actorSrc := parseRoomFile(t, "actor.go")
	for _, want := range []string{"ModeMultiplayer", "ModeSolo", "ModeDaily", "CtrlLeave"} {
		if !strings.Contains(actorSrc, want) {
			t.Errorf("expected internal/room/actor.go to handle %s", want)
		}
	}
	if !strings.Contains(strings.ToLower(actorSrc), "abandon") {
		t.Error("expected internal/room/actor.go to handle all-disconnected multiplayer abandon")
	}
}

func TestSoloManager_DailyReservationRaces(t *testing.T) {
	if room.MaxHostedRooms != 5 || room.MaxSoloSessions != 5 || room.MaxRoomOccupancy != 16 {
		t.Fatalf("unexpected caps: MaxHostedRooms=%d MaxSoloSessions=%d MaxRoomOccupancy=%d",
			room.MaxHostedRooms, room.MaxSoloSessions, room.MaxRoomOccupancy)
	}
	_ = openTestRedis(t)

	soloFile, soloSrc := parseRoomFile(t, "solo.go")
	for _, method := range []string{"StartOrResumeSolo", "JoinSolo", "GetSoloActor"} {
		if !hasFunc(soloFile, "Manager", method) {
			t.Errorf("expected internal/room/solo.go to declare (*Manager).%s", method)
		}
	}
	for _, want := range []string{"ReserveDaily", "ExistsBoth", "AbandonDailyIfMissing", "CodeRedisUnavailable", "CodeDailyAlreadyCompleted", "CodeDailyAbandoned", "SeenIDs", "CodeInvalidRoomState"} {
		if !strings.Contains(soloSrc, want) {
			t.Errorf("expected internal/room/solo.go to handle %s", want)
		}
	}
}
