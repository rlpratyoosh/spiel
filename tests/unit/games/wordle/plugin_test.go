package wordle_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games/wordle"
)

func testWordleDS() *dataset.WordleData {
	answers := []string{"apple", "brick", "crane"}
	valid := map[string]struct{}{
		"apple": {}, "brick": {}, "crane": {}, "slate": {}, "wrong": {},
	}
	return &dataset.WordleData{Answers: answers, ValidGuesses: valid}
}

func TestWordlePlugin_DailyDeterminismAndSoloReplay(t *testing.T) {
	p := wordle.New(testWordleDS())
	u := uuid.New()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	tr1, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 42, Mode: game.ModeDaily,
		Players: []game.MatchPlayer{{UserID: u, DisplayName: "A"}},
		Config:  json.RawMessage(`{"round_seconds":60}`), Now: now,
	})
	if err != nil {
		t.Fatalf("NewMatch daily 1: %v", err)
	}
	tr2, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 42, Mode: game.ModeDaily,
		Players: []game.MatchPlayer{{UserID: u, DisplayName: "A"}},
		Config:  json.RawMessage(`{}`), Now: now,
	})
	if err != nil {
		t.Fatalf("NewMatch daily 2: %v", err)
	}
	b1, _ := p.MarshalState(tr1.State)
	b2, _ := p.MarshalState(tr2.State)
	var s1, s2 wordle.MatchState
	_ = json.Unmarshal(b1, &s1)
	_ = json.Unmarshal(b2, &s2)
	if s1.TargetWord != s2.TargetWord {
		t.Fatalf("daily targets differ for identical seed: %q vs %q", s1.TargetWord, s2.TargetWord)
	}

	// Solo replay respects SeenIDs and emits UsedIDs.
	soloTr, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 99, Mode: game.ModeSolo,
		Players: []game.MatchPlayer{{UserID: u, DisplayName: "A"}},
		SeenIDs: []string{"apple", "brick"}, Now: now,
	})
	if err != nil {
		t.Fatalf("NewMatch solo: %v", err)
	}
	sb, _ := p.MarshalState(soloTr.State)
	var ss wordle.MatchState
	_ = json.Unmarshal(sb, &ss)
	if ss.TargetWord != "crane" {
		t.Fatalf("expected SeenIDs to leave only crane, got %q", ss.TargetWord)
	}
	// Solve it and check UsedIDs.
	solvedTr, err := p.HandleAction(soloTr.State, u, game.Action{
		Type: wordle.ActionGuess, Payload: json.RawMessage(`{"word":"crane"}`),
	}, now)
	if err != nil || !solvedTr.Finished {
		t.Fatalf("expected solved finish, got finished=%v err=%v", solvedTr.Finished, err)
	}
	res, ok := p.MatchResult(solvedTr.State)
	if !ok || len(res.UsedIDs) != 1 || res.UsedIDs[0] != "crane" {
		t.Fatalf("unexpected MatchResult UsedIDs: %+v", res)
	}
	if res.Players[0].Score != 600 {
		t.Fatalf("expected 1st-guess score 600, got %d", res.Players[0].Score)
	}
}

func TestWordlePlugin_PrivacyAndInvalidWord(t *testing.T) {
	p := wordle.New(testWordleDS())
	u1, u2 := uuid.New(), uuid.New()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	tr, err := p.NewMatch(game.MatchInitContext{
		MatchID: uuid.New(), Seed: 7, Mode: game.ModeMultiplayer,
		Players: []game.MatchPlayer{{UserID: u1, DisplayName: "Alice"}, {UserID: u2, DisplayName: "Bob"}},
		Config:  json.RawMessage(`{"round_seconds":180}`), Now: now,
	})
	if err != nil {
		t.Fatalf("NewMatch: %v", err)
	}

	// Invalid word sends private event without consuming a guess.
	invTr, err := p.HandleAction(tr.State, u1, game.Action{
		Type: wordle.ActionGuess, Payload: json.RawMessage(`{"word":"zzzzz"}`),
	}, now)
	if err != nil {
		t.Fatalf("HandleAction invalid: %v", err)
	}
	if len(invTr.Events) != 1 || invTr.Events[0].Type != wordle.EventInvalidWord || invTr.Events[0].TargetUserID == nil || *invTr.Events[0].TargetUserID != u1 {
		t.Fatalf("expected private invalid_word event to u1, got %+v", invTr.Events)
	}

	// Valid guess must not leak letters to opponent or target_word to active/spectator viewers.
	gTr, err := p.HandleAction(invTr.State, u1, game.Action{
		Type: wordle.ActionGuess, Payload: json.RawMessage(`{"word":"slate"}`),
	}, now)
	if err != nil {
		t.Fatalf("HandleAction valid: %v", err)
	}
	oppView, _ := p.ViewForPlayer(gTr.State, u2)
	if strings.Contains(string(oppView), "slate") || strings.Contains(string(oppView), "target_word") {
		t.Fatalf("opponent view leaked guess or target_word: %s", oppView)
	}
	specView, _ := p.ViewForPlayer(gTr.State, uuid.Nil)
	if strings.Contains(string(specView), "target_word") {
		t.Fatalf("spectator view leaked target_word: %s", specView)
	}
}
