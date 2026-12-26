package higherlower_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games/higherlower"
)

func testHigherLowerDS() *dataset.HigherLowerData {
	items := make([]dataset.DeckItem, 20)
	for i := range 20 {
		items[i] = dataset.DeckItem{
			ID:       string(rune('a' + i)),
			Name:     "Item " + string(rune('A'+i)),
			Subtitle: "sub",
			Value:    float64(100 + i*10),
		}
	}
	deck := dataset.Deck{DeckID: "test", Title: "Test", MetricLabel: "Score", Unit: "pts", Items: items}
	return &dataset.HigherLowerData{Decks: []dataset.Deck{deck}, DecksByID: map[string]dataset.Deck{"test": deck}}
}

func TestHigherLowerPlugin_HidesItemBAndEliminationDisconnect(t *testing.T) {
	p := higherlower.New(testHigherLowerDS())
	u1, u2 := uuid.New(), uuid.New()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	tr, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 55, Mode: game.ModeMultiplayer,
		Players: []game.MatchPlayer{{UserID: u1, DisplayName: "Alice"}, {UserID: u2, DisplayName: "Bob"}},
		Config:  json.RawMessage(`{"variant":"elimination","deck":"test","round_ms":10000}`),
		Now:     now,
	})
	if err != nil {
		t.Fatalf("NewMatch: %v", err)
	}

	// Item B value must be hidden during PhasePlaying.
	view, _ := p.ViewForPlayer(tr.State, u1)
	var v struct {
		Pair struct {
			ItemB struct {
				Value *float64 `json:"value"`
			} `json:"item_b"`
		} `json:"pair"`
	}
	_ = json.Unmarshal(view, &v)
	if v.Pair.ItemB.Value != nil {
		t.Fatalf("ItemB value leaked during playing phase: %s", view)
	}

	// Pick correctly for u1, then disconnect u2 -> u1's locked-in round score must be scored!
	st := tr.State.(*higherlower.MatchState)
	choice := higherlower.ChoiceHigher
	if st.CurrentPair.ItemB.Value < st.CurrentPair.ItemA.Value {
		choice = higherlower.ChoiceLower
	}
	pickPayload, _ := json.Marshal(map[string]string{"choice": choice})
	pickTr, err := p.HandleAction(tr.State, u1, game.Action{Type: higherlower.ActionPick, Payload: pickPayload}, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("HandleAction pick: %v", err)
	}

	discTr, err := p.OnPlayerDisconnect(pickTr.State, u2, now.Add(3*time.Second))
	if err != nil || !discTr.Finished {
		t.Fatalf("expected elimination match to finish on last opponent disconnect, finished=%v err=%v", discTr.Finished, err)
	}
	res, ok := p.MatchResult(discTr.State)
	if !ok {
		t.Fatal("expected MatchResult")
	}
	if res.Players[0].UserID != u1 || res.Players[0].Score == 0 {
		t.Fatalf("expected u1 to have scored locked-in round pick before finish, got %+v", res.Players)
	}

	// Solo Endless has HasWinCondition: false.
	soloTr, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 1, Mode: game.ModeSolo,
		Players: []game.MatchPlayer{{UserID: u1, DisplayName: "Alice"}},
		Config:  json.RawMessage(`{"deck":"test"}`), Now: now,
	})
	if err != nil {
		t.Fatalf("NewMatch solo: %v", err)
	}
	soloView, _ := p.ViewForPlayer(soloTr.State, u1)
	if !strings.Contains(string(soloView), `"mode":"solo"`) {
		t.Fatalf("expected solo mode in view, got %s", soloView)
	}
}
