package room_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/game"
	"spiel/internal/redisstore"
	"spiel/internal/room"
	"spiel/tests/testutil"
)

func newTestManager() *room.Manager {
	reg := game.NewRegistry()
	_ = reg.Register(testutil.NewDummyPlugin("dummy"))
	return room.NewManager(room.ManagerDeps{
		Registry:       reg,
		ReconnectGrace: 100 * time.Millisecond,
		RoomIdleTTL:    5 * time.Minute,
	})
}

func makeUser(name string) auth.User {
	return auth.User{
		ID:          uuid.New(),
		Username:    name,
		DisplayName: name,
		AvatarColor: "indigo",
		Role:        "user",
	}
}

func TestRoomManager_RoomCodeJoinAndLeaveLifecycle(t *testing.T) {
	mgr := newTestManager()
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	host := makeUser("host")
	guest := makeUser("guest")

	code, err := mgr.CreateRoom(context.Background(), host)
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	actor, ok := mgr.GetRoomActor(code)
	if !ok {
		t.Fatal("expected room actor to exist")
	}

	snap, _, err := mgr.JoinRoom(context.Background(), code, guest)
	if err != nil {
		t.Fatalf("JoinRoom guest: %v", err)
	}
	if len(snap.Players) != 2 {
		t.Fatalf("expected 2 players, got %d", len(snap.Players))
	}

	// Host selects game, starts match.
	reply := make(chan error, 1)
	selPayload, _ := json.Marshal(map[string]any{"game_slug": "dummy", "config": map[string]any{}})
	if err := actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.select_game", Payload: selPayload, ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue select_game: %v", err)
	}
	if err := <-reply; err != nil {
		t.Fatalf("select_game failed: %v", err)
	}

	// Starting while guest is not ready must fail with CodeInvalidRoomState.
	if err := actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.start", ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue unready start: %v", err)
	}
	if err := <-reply; err == nil {
		t.Fatal("expected start to fail while guest is not ready")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != apperr.CodeInvalidRoomState {
		t.Fatalf("expected CodeInvalidRoomState for unready guest, got %v", err)
	}

	// Guest readies up, then host starts match.
	readyPayload, _ := json.Marshal(map[string]any{"ready": true})
	if err := actor.EnqueueAction(room.ActionCommand{UserID: guest.ID, Type: "lobby.set_ready", Payload: readyPayload, ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue set_ready: %v", err)
	}
	if err := <-reply; err != nil {
		t.Fatalf("set_ready failed: %v", err)
	}

	if err := actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.start", ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue start: %v", err)
	}
	if err := <-reply; err != nil {
		t.Fatalf("start failed: %v", err)
	}

	// Late spectator gets uuid.Nil view during playing state.
	spec := makeUser("spec")
	specSnap, _, err := mgr.JoinRoom(context.Background(), code, spec)
	if err != nil {
		t.Fatalf("JoinRoom spectator: %v", err)
	}
	if specSnap.Status != redisstore.RoomStatusPlaying {
		t.Fatalf("expected playing status, got %s", specSnap.Status)
	}
	var view struct {
		Viewer string `json:"viewer"`
	}
	if err := json.Unmarshal(specSnap.GameState, &view); err != nil {
		t.Fatalf("unmarshal spectator view: %v", err)
	}
	if view.Viewer != uuid.Nil.String() {
		t.Fatalf("spectator received viewer %s, want uuid.Nil", view.Viewer)
	}

	// lobby.kick accepts user_id (spec section 9).
	kickPayload, _ := json.Marshal(map[string]any{"user_id": guest.ID})
	if err := actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.kick", Payload: kickPayload, ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue kick: %v", err)
	}
	if err := <-reply; err != nil {
		t.Fatalf("kick with user_id failed: %v", err)
	}

	// Finish match and verify lobby.select_game is allowed in postmatch.
	finPayload, _ := json.Marshal(map[string]any{"type": "finish", "payload": map[string]any{}})
	if err := actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "game.action", Payload: finPayload, ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue finish: %v", err)
	}
	if err := <-reply; err != nil {
		t.Fatalf("finish failed: %v", err)
	}

	if err := actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.select_game", Payload: selPayload, ReplyCh: reply}); err != nil {
		t.Fatalf("enqueue postmatch select_game: %v", err)
	}
	if err := <-reply; err != nil {
		t.Fatalf("postmatch select_game failed: %v", err)
	}
}

func TestRoomManager_MultiTabAndGraceAndDailyLeave(t *testing.T) {
	mgr := newTestManager()
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	host := makeUser("host")
	code, err := mgr.CreateRoom(context.Background(), host)
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	actor, _ := mgr.GetRoomActor(code)

	// Open 2 tabs, close 1 -> must stay connected.
	done := make(chan error, 1)
	actor.EnqueueControl(room.ControlCommand{Kind: room.CtrlUserConnected, UserID: host.ID, Done: done})
	<-done
	actor.EnqueueControl(room.ControlCommand{Kind: room.CtrlUserConnected, UserID: host.ID, Done: done})
	<-done
	actor.EnqueueControl(room.ControlCommand{Kind: room.CtrlUserDisconnected, UserID: host.ID, Done: done})
	<-done

	snap, _ := actor.SnapshotFor(host.ID)
	if snap.Players[0].Status != redisstore.SeatConnected {
		t.Fatalf("expected connected after closing 1 of 2 tabs, got %s", snap.Players[0].Status)
	}

	// Close 2nd tab -> transitions to reconnecting (NOT immediately removed/migrated).
	actor.EnqueueControl(room.ControlCommand{Kind: room.CtrlUserDisconnected, UserID: host.ID, Done: done})
	<-done
	snap, _ = actor.SnapshotFor(host.ID)
	if snap.Players[0].Status != redisstore.SeatReconnecting {
		t.Fatalf("expected reconnecting after closing last tab, got %s", snap.Players[0].Status)
	}

	// Solo Unlimited: lobby.leave unregisters immediately.
	soloRes, err := mgr.StartOrResumeSolo(context.Background(), host, "dummy", game.ModeSolo, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("StartOrResumeSolo: %v", err)
	}
	soloActor, ok := mgr.GetSoloActor(soloRes.SessionID)
	if !ok {
		t.Fatal("expected solo actor")
	}
	soloActor.EnqueueControl(room.ControlCommand{Kind: room.CtrlLeave, UserID: host.ID, Done: done})
	<-done
	if _, stillThere := mgr.GetSoloActor(soloRes.SessionID); stillThere {
		t.Fatal("expected solo actor to be unregistered after lobby.leave")
	}

	// MaxHostedRooms check (room code still exists, verifying error code mapping works).
	for range 4 {
		if _, err := mgr.CreateRoom(context.Background(), host); err != nil {
			t.Fatalf("CreateRoom within cap: %v", err)
		}
	}
	if _, err := mgr.CreateRoom(context.Background(), host); err == nil {
		t.Fatal("expected CodeTooManyRooms on 6th room")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != apperr.CodeTooManyRooms {
		t.Fatalf("expected CodeTooManyRooms, got %v", err)
	}
}

func TestRoomManager_AllLeaveMidMatchFreesHostedSlot(t *testing.T) {
	mgr := newTestManager()
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	host := makeUser("host")
	guest := makeUser("guest")

	code, err := mgr.CreateRoom(context.Background(), host)
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	actor, _ := mgr.GetRoomActor(code)

	if _, _, err := mgr.JoinRoom(context.Background(), code, guest); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	reply := make(chan error, 1)
	selPayload, _ := json.Marshal(map[string]any{"game_slug": "dummy", "config": map[string]any{}})
	_ = actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.select_game", Payload: selPayload, ReplyCh: reply})
	if err := <-reply; err != nil {
		t.Fatalf("select_game: %v", err)
	}
	readyPayload, _ := json.Marshal(map[string]any{"ready": true})
	_ = actor.EnqueueAction(room.ActionCommand{UserID: guest.ID, Type: "lobby.set_ready", Payload: readyPayload, ReplyCh: reply})
	if err := <-reply; err != nil {
		t.Fatalf("set_ready: %v", err)
	}
	_ = actor.EnqueueAction(room.ActionCommand{UserID: host.ID, Type: "lobby.start", ReplyCh: reply})
	if err := <-reply; err != nil {
		t.Fatalf("start: %v", err)
	}

	done := make(chan error, 1)
	actor.EnqueueControl(room.ControlCommand{Kind: room.CtrlLeave, UserID: guest.ID, Done: done})
	<-done
	actor.EnqueueControl(room.ControlCommand{Kind: room.CtrlLeave, UserID: host.ID, Done: done})
	<-done

	if _, stillThere := mgr.GetRoomActor(code); stillThere {
		t.Fatal("expected room to be abandoned and unregistered once all players left mid-match")
	}
}
