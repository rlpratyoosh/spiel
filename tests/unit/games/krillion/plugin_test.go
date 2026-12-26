package krillion_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games/krillion"
)

func testKrillionDS() *dataset.KrillionData {
	prompts := make([]dataset.KrillionPrompt, 7)
	byID := make(map[string]dataset.KrillionPrompt, 7)
	for i := range 7 {
		id := fmt.Sprintf("p%d", i+1)
		p := dataset.KrillionPrompt{
			ID:   id,
			Text: fmt.Sprintf("Prompt %d", i+1),
			Entries: []dataset.KrillionEntry{
				{
					CanonicalID:         "secret_rare",
					Canonical:           "Secretland",
					Aliases:             []string{"Hiddenburg"},
					Tier:                dataset.TierRare,
					NormalizedCanonical: "secretland",
					NormalizedAliases:   []string{"hiddenburg"},
				},
			},
		}
		prompts[i] = p
		byID[id] = p
	}
	return &dataset.KrillionData{Prompts: prompts, PromptsByID: byID}
}

func TestKrillionPlugin_CollisionAntiProbingAndZeroLeak(t *testing.T) {
	p := krillion.New(testKrillionDS())
	u1, u2 := uuid.New(), uuid.New()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	tr, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 123, Mode: game.ModeMultiplayer,
		Players: []game.MatchPlayer{{UserID: u1, DisplayName: "Alice"}, {UserID: u2, DisplayName: "Bob"}},
		Config:  json.RawMessage(`{"preview_seconds":3,"round_seconds":25}`), Now: now,
	})
	if err != nil {
		t.Fatalf("NewMatch: %v", err)
	}

	// Reject during preview phase.
	prevTr, _ := p.HandleAction(tr.State, u1, game.Action{
		Type: krillion.ActionSubmitAnswer, Payload: json.RawMessage(`{"answer":"Secretland"}`),
	}, now.Add(time.Second))
	if len(prevTr.Events) != 1 || prevTr.Events[0].Type != krillion.EventInvalidAnswer {
		t.Fatalf("expected invalid_answer in preview, got %+v", prevTr.Events)
	}

	// Advance past preview via overdue submission.
	activeNow := now.Add(3 * time.Second)
	longPayload, _ := json.Marshal(map[string]string{"answer": strings.Repeat("a", 121)})
	longTr, _ := p.HandleAction(prevTr.State, u1, game.Action{
		Type: krillion.ActionSubmitAnswer, Payload: longPayload,
	}, activeNow)
	if len(longTr.Events) != 1 || !strings.Contains(string(longTr.Events[0].Payload), "too_long") {
		t.Fatalf("expected too_long rejection, got %+v", longTr.Events)
	}

	// Player 1 submits canonical, Player 2 submits alias -> collision halves 50 -> 25 (or tier points/2).
	t1, _ := p.HandleAction(longTr.State, u1, game.Action{
		Type: krillion.ActionSubmitAnswer, Payload: json.RawMessage(`{"answer":"Secretland"}`),
	}, activeNow.Add(time.Second))
	// Cooldown check for u1 would trigger if submitting again <750ms.
	t2, _ := p.HandleAction(t1.State, u2, game.Action{
		Type: krillion.ActionSubmitAnswer, Payload: json.RawMessage(`{"answer":"Hiddenburg"}`),
	}, activeNow.Add(time.Second))

	v1, _ := p.ViewForPlayer(t2.State, u1)
	if strings.Contains(string(v1), "secret_rare") || strings.Contains(string(v1), "Hiddenburg") {
		t.Fatalf("view leaked canonical_id or other player alias: %s", v1)
	}

	var parsed struct {
		Phase   string `json:"phase"`
		Players []struct {
			UserID    uuid.UUID `json:"user_id"`
			Collision bool      `json:"collision"`
			Points    int       `json:"points"`
		} `json:"players"`
	}
	if err := json.Unmarshal(v1, &parsed); err != nil {
		t.Fatalf("unmarshal view: %v", err)
	}
	if krillion.Phase(parsed.Phase) != krillion.PhaseReveal {
		t.Fatalf("expected early reveal once all active players locked, got %s", parsed.Phase)
	}
	wantPts := krillion.TierPoints(dataset.TierRare) / 2
	for _, pl := range parsed.Players {
		if !pl.Collision || pl.Points != wantPts {
			t.Fatalf("expected collision with %d points, got %+v", wantPts, pl)
		}
	}
}
