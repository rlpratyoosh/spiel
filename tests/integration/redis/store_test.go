//go:build integration

package redis_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"spiel/internal/apperr"
	"spiel/internal/redisstore"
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
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to connect to redis: %v", err)
		}
		t.Skipf("redis unavailable: %v", err)
	}
	if err := client.Ping(ctx); err != nil {
		_ = client.Close()
		if os.Getenv("SPIEL_TEST_REQUIRE_SERVICES") == "1" {
			t.Fatalf("failed to ping redis: %v", err)
		}
		t.Skipf("redis ping failed: %v", err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})
	return client
}

func TestRedis_WrapUnavailableAndKeys(t *testing.T) {
	wrapped := redisstore.WrapUnavailable(errors.New("connection refused"))
	appErr, ok := apperr.As(wrapped)
	if !ok {
		t.Fatalf("expected WrapUnavailable to return *apperr.Error, got %T: %v", wrapped, wrapped)
	}
	if appErr.Code != apperr.CodeRedisUnavailable {
		t.Errorf("Code = %q, want %q", appErr.Code, apperr.CodeRedisUnavailable)
	}
	if !redisstore.IsNotFound(redis.Nil) {
		t.Error("IsNotFound(redis.Nil) = false, want true")
	}
	if redisstore.IsNotFound(errors.New("other")) {
		t.Error("IsNotFound(other) = true, want false")
	}

	if got := redisstore.RoomMetaKey("K7QM"); got != "spiel:room:K7QM" {
		t.Errorf("RoomMetaKey = %q", got)
	}
	if got := redisstore.RoomPlayersKey("K7QM"); got != "spiel:room:K7QM:players" {
		t.Errorf("RoomPlayersKey = %q", got)
	}
	if got := redisstore.RoomKicksKey("K7QM"); got != "spiel:room:K7QM:kicks" {
		t.Errorf("RoomKicksKey = %q", got)
	}
	if got := redisstore.RoomMatchKey("K7QM"); got != "spiel:room:K7QM:match" {
		t.Errorf("RoomMatchKey = %q", got)
	}
	if got := redisstore.RoomEventsChannel("K7QM"); got != "spiel:room:K7QM:events" {
		t.Errorf("RoomEventsChannel = %q", got)
	}
	if got := redisstore.SoloMetaKey("s1"); got != "spiel:solo:s1" {
		t.Errorf("SoloMetaKey = %q", got)
	}
	if got := redisstore.SoloMatchKey("s1"); got != "spiel:solo:s1:match" {
		t.Errorf("SoloMatchKey = %q", got)
	}
	if got := redisstore.SoloEventsChannel("s1"); got != "spiel:solo:s1:events" {
		t.Errorf("SoloEventsChannel = %q", got)
	}
}

func TestPubSub_EnvelopeAndRevocation(t *testing.T) {
	client := openTestRedis(t)
	ps := redisstore.NewPubSub(client)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	roomCh := redisstore.RoomEventsChannel("TEST")
	msgs, unsub, err := ps.Subscribe(ctx, roomCh)
	if err != nil {
		t.Fatalf("Subscribe room channel failed: %v", err)
	}
	defer func() { _ = unsub() }()

	target := uuid.New()
	wantEnv := redisstore.Envelope{
		Seq:             7,
		Ephemeral:       false,
		TargetUserID:    &target,
		PersonalStreaks: map[uuid.UUID]int{target: 3},
		Message:         json.RawMessage(`{"type":"test.event"}`),
	}
	if err := ps.PublishEnvelope(ctx, roomCh, wantEnv); err != nil {
		t.Fatalf("PublishEnvelope failed: %v", err)
	}

	select {
	case raw := <-msgs:
		var got redisstore.Envelope
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal envelope: %v", err)
		}
		if got.Seq != wantEnv.Seq {
			t.Errorf("Seq = %d, want %d", got.Seq, wantEnv.Seq)
		}
		if got.TargetUserID == nil || *got.TargetUserID != target {
			t.Errorf("TargetUserID = %v, want %v", got.TargetUserID, target)
		}
		if string(got.Message) != string(wantEnv.Message) {
			t.Errorf("Message = %s, want %s", got.Message, wantEnv.Message)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for room envelope")
	}

	revMsgs, revUnsub, err := ps.Subscribe(ctx, redisstore.ChannelAuthRevocations)
	if err != nil {
		t.Fatalf("Subscribe revocation channel failed: %v", err)
	}
	defer func() { _ = revUnsub() }()

	wantRev := redisstore.RevocationEvent{
		UserID: uuid.New(),
		Reason: redisstore.RevocationPasswd,
	}
	if err := ps.PublishRevocation(ctx, wantRev); err != nil {
		t.Fatalf("PublishRevocation failed: %v", err)
	}

	select {
	case raw := <-revMsgs:
		var got redisstore.RevocationEvent
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("unmarshal revocation: %v", err)
		}
		if got.UserID != wantRev.UserID || got.Reason != wantRev.Reason {
			t.Errorf("got revocation %+v, want %+v", got, wantRev)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for revocation event")
	}
}

func TestRoomStore_TryCreateAndCheckpoint(t *testing.T) {
	client := openTestRedis(t)
	ctx := context.Background()
	store := redisstore.NewRoomStore(client, 5*time.Minute)
	code := "TEST"
	defer func() { _ = store.DeleteRoom(ctx, code) }()

	rec := redisstore.RoomRecord{
		Code:          code,
		HostID:        uuid.New(),
		Status:        redisstore.RoomStatusLobby,
		GameConfig:    json.RawMessage(`{}`),
		SessionScores: map[uuid.UUID]int{},
		NextJoinSeq:   1,
		Seq:           1,
		CreatedAt:     time.Now().UTC(),
	}
	created, err := store.TryCreateRoom(ctx, rec)
	if err != nil || !created {
		t.Fatalf("first TryCreateRoom = (%v, %v), want (true, nil)", created, err)
	}
	createdAgain, err := store.TryCreateRoom(ctx, rec)
	if err != nil || createdAgain {
		t.Fatalf("duplicate TryCreateRoom = (%v, %v), want (false, nil)", createdAgain, err)
	}

	rec.Seq = 2
	if err := store.SaveCheckpoint(ctx, rec, map[uuid.UUID]redisstore.PlayerSeat{}, []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("SaveCheckpoint: %v", err)
	}
	loaded, err := store.LoadRoom(ctx, code)
	if err != nil || loaded.Seq != 2 {
		t.Fatalf("LoadRoom = (%+v, %v), want Seq=2", loaded, err)
	}
}

func TestSoloStore_ExistsBoth(t *testing.T) {
	client := openTestRedis(t)
	ctx := context.Background()
	store := redisstore.NewSoloStore(client, 5*time.Minute)
	id := uuid.New()
	defer func() { _ = store.Delete(ctx, id) }()

	exists, err := store.ExistsBoth(ctx, id)
	if err != nil || exists {
		t.Fatalf("ExistsBoth before create = (%v, %v), want (false, nil)", exists, err)
	}

	rec := redisstore.SoloRecord{
		SessionID: id,
		UserID:    uuid.New(),
		GameSlug:  "dummy",
		Mode:      "daily",
		Status:    redisstore.RoomStatusPlaying,
		Config:    json.RawMessage(`{}`),
		Seq:       1,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := store.Create(ctx, rec, []byte(`{"state":1}`)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	exists, err = store.ExistsBoth(ctx, id)
	if err != nil || !exists {
		t.Fatalf("ExistsBoth after create = (%v, %v), want (true, nil)", exists, err)
	}
}
