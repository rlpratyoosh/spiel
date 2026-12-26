package room

import (
	"github.com/google/uuid"

	"spiel/internal/game"
)

// ComputeSessionDeltas returns per-player session scoreboard deltas computed as:
// max(0, activeCount - rank + 1) + (1 if won else 0).
func ComputeSessionDeltas(results []game.PlayerResult, activeCount int) map[uuid.UUID]int {
	if activeCount < 2 {
		return map[uuid.UUID]int{}
	}
	deltas := make(map[uuid.UUID]int, len(results))
	for _, r := range results {
		base := activeCount - r.Rank + 1
		if base < 0 {
			base = 0
		}
		bonus := 0
		if r.Won {
			bonus = 1
		}
		deltas[r.UserID] = base + bonus
	}
	return deltas
}
