package wordbomb_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games/wordbomb"
)

func testWordBombDS() *dataset.WordBombData {
	words := []string{"apple", "apricot", "apply", "banana", "bandana", "banter"}
	set := make(map[string]struct{}, len(words))
	for _, w := range words {
		set[w] = struct{}{}
	}
	return &dataset.WordBombData{Words: words, WordSet: set}
}

func TestWordBombPlugin_TypingDoesNotMutateAndExhaustionTies(t *testing.T) {
	p := wordbomb.New(testWordBombDS())
	u1, u2 := uuid.New(), uuid.New()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	tr, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 11, Mode: game.ModeMultiplayer,
		Players: []game.MatchPlayer{{UserID: u1, DisplayName: "Alice"}, {UserID: u2, DisplayName: "Bob"}},
		Config:  json.RawMessage(`{"starting_lives":2,"initial_fuse_ms":8000,"difficulty":"hard","alphabet_mode":"21"}`),
		Now:     now,
	})
	if err != nil {
		t.Fatalf("NewMatch: %v", err)
	}

	beforeBytes, _ := p.MarshalState(tr.State)

	// Ephemeral typing must set SkipCheckpoint=true and must NOT mutate durable state.
	typTr, err := p.HandleAction(tr.State, u1, game.Action{
		Type: wordbomb.ActionTyping, Payload: json.RawMessage(`{"draft":"abc"}`),
	}, now.Add(50*time.Millisecond))
	if err != nil {
		t.Fatalf("HandleAction typing: %v", err)
	}
	if !typTr.SkipCheckpoint {
		t.Fatal("expected SkipCheckpoint=true for typing")
	}
	if len(typTr.Events) != 1 || typTr.Events[0].Type != wordbomb.EventTypingUpdate {
		t.Fatalf("expected typing_update event, got %+v", typTr.Events)
	}
	afterBytes, _ := p.MarshalState(typTr.State)
	if string(beforeBytes) != string(afterBytes) {
		t.Fatalf("typing mutated durable MatchState:\nbefore: %s\nafter:  %s", beforeBytes, afterBytes)
	}

	// Throttle check: <100ms later emits zero events.
	throtTr, _ := p.HandleAction(tr.State, u1, game.Action{
		Type: wordbomb.ActionTyping, Payload: json.RawMessage(`{"draft":"abcd"}`),
	}, now.Add(90*time.Millisecond))
	if len(throtTr.Events) != 0 {
		t.Fatalf("expected throttled typing to emit 0 events, got %d", len(throtTr.Events))
	}

	// Exhaustion ties all surviving players at rank 1.
	st := tr.State.(*wordbomb.MatchState)
	st.UsedWords = map[string]bool{"apple": true, "apricot": true, "apply": true, "banana": true, "bandana": true, "banter": true}
	st.Exhausted = true
	st.Finished = true
	st.Players[0].AcceptedWords = 5
	st.Players[1].AcceptedWords = 1
	res, ok := p.MatchResult(st)
	if !ok {
		t.Fatal("expected MatchResult")
	}
	if res.Players[0].Rank != 1 || res.Players[1].Rank != 1 || !res.Players[0].Won || !res.Players[1].Won {
		t.Fatalf("expected all surviving players tied at rank 1 on exhaustion, got %+v", res.Players)
	}

	// Verify MergeExtraStats preserves best_word_streak max.
	merged, err := p.MergeExtraStats(json.RawMessage(`{"best_word_streak":4}`), json.RawMessage(`{"best_word_streak":7}`))
	if err != nil || !strings.Contains(string(merged), "7") {
		t.Fatalf("MergeExtraStats = (%s, %v), want 7", merged, err)
	}
}
