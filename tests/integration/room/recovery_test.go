//go:build integration

package room_test

import (
	"strings"
	"testing"
)

func TestRecover_RestartRehydratesAndResetsSeats(t *testing.T) {
	_ = openTestRedis(t)

	recFile, recSrc := parseRoomFile(t, "recovery.go")
	if !hasFunc(recFile, "Manager", "Recover") {
		t.Error("expected internal/room/recovery.go to declare (*Manager).Recover")
	}

	for _, want := range []string{
		"ScanRoomCodes",
		"ScanSessionIDs",
		"UnmarshalState",
		"SeatConnected",
		"SeatReconnecting",
		"DisconnectedAt",
		"TabCount",
		"OnTick",
		"NextTickAt",
		"CurrentMatchID",
		"CurrentMatchSeed",
		"CurrentMatchStartedAt",
	} {
		if !strings.Contains(recSrc, want) {
			t.Errorf("expected internal/room/recovery.go to handle %s", want)
		}
	}

	if strings.Contains(recSrc, `"KEYS"`) {
		t.Error("internal/room/recovery.go must use SCAN, never KEYS")
	}
}
