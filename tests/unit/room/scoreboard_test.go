package room_test

import (
	"testing"

	"github.com/google/uuid"

	"spiel/internal/game"
	"spiel/internal/room"
)

func TestComputeSessionDeltas_TiesAndSingle(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()

	// Single player gets zero delta.
	single := room.ComputeSessionDeltas([]game.PlayerResult{
		{UserID: a, Rank: 1, Score: 100, Won: true},
	}, 1)
	if len(single) != 0 {
		t.Fatalf("expected empty deltas for single player, got %v", single)
	}

	// Tie at rank 1 (both winners) + rank 3: N=3 -> rank1 gets (3-1+1)+1=4, rank3 gets (3-3+1)=1.
	tied := room.ComputeSessionDeltas([]game.PlayerResult{
		{UserID: a, Rank: 1, Score: 100, Won: true},
		{UserID: b, Rank: 1, Score: 100, Won: true},
		{UserID: c, Rank: 3, Score: 50, Won: false},
	}, 3)
	if tied[a] != 4 || tied[b] != 4 || tied[c] != 1 {
		t.Fatalf("tied deltas = %v, want {a:4 b:4 c:1}", tied)
	}

	// No winner bonus when Won is false.
	noWin := room.ComputeSessionDeltas([]game.PlayerResult{
		{UserID: a, Rank: 1, Score: 10, Won: false},
		{UserID: b, Rank: 2, Score: 5, Won: false},
	}, 2)
	if noWin[a] != 2 || noWin[b] != 1 {
		t.Fatalf("noWin deltas = %v, want {a:2 b:1}", noWin)
	}
}
