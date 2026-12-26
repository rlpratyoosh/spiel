package room_test

import (
	"go/ast"
	"strings"
	"testing"
)

func TestComputeSessionDeltas_TiesAndSingle(t *testing.T) {
	f, src := parseRoomFile(t, "scoreboard.go")
	fn := findFunc(f, "", "ComputeSessionDeltas")
	if fn == nil {
		t.Fatal("expected internal/room/scoreboard.go to declare ComputeSessionDeltas(results []game.PlayerResult, activeCount int) map[uuid.UUID]int")
	}
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 2 {
		t.Error("expected ComputeSessionDeltas to take (results []game.PlayerResult, activeCount int)")
	}
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		t.Error("expected ComputeSessionDeltas to return map[uuid.UUID]int")
	}
	if !hasImport(f, "spiel/internal/game") || !hasImport(f, "github.com/google/uuid") {
		t.Error("expected internal/room/scoreboard.go to import spiel/internal/game and github.com/google/uuid")
	}

	var hasRank, hasWon, hasZeroClamp bool
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch sel.Sel.Name {
		case "Rank":
			hasRank = true
		case "Won":
			hasWon = true
		}
		return true
	})
	if !hasRank {
		t.Error("expected ComputeSessionDeltas to compute base points using PlayerResult.Rank")
	}
	if !hasWon {
		t.Error("expected ComputeSessionDeltas to add win bonus only when PlayerResult.Won is true")
	}
	if strings.Contains(src, "< 0") || strings.Contains(src, "max(0") {
		hasZeroClamp = true
	}
	if !hasZeroClamp {
		t.Error("expected ComputeSessionDeltas to clamp base points at 0 (max(0, activeCount - rank + 1))")
	}

	for _, slug := range []string{"wordle", "krillion", "wordbomb", "higherlower"} {
		if strings.Contains(src, slug) {
			t.Errorf("internal/room/scoreboard.go must remain game-agnostic and not reference %q", slug)
		}
	}
}
