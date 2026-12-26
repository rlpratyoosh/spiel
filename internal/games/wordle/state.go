package wordle

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

type GuessRecord struct {
	Word  string       `json:"word"`
	Tiles [5]TileState `json:"tiles"`
}

type PlayerState struct {
	UserID          uuid.UUID     `json:"user_id"`
	DisplayName     string        `json:"display_name"`
	AvatarColor     string        `json:"avatar_color"`
	Guesses         []GuessRecord `json:"guesses"`
	Solved          bool          `json:"solved"`
	Failed          bool          `json:"failed"`
	Forfeited       bool          `json:"forfeited"`
	Finished        bool          `json:"finished"`
	SolveDurationMs int64         `json:"solve_duration_ms"`
	GreenMask       uint8         `json:"green_mask"`
	GreenYellowMask uint8         `json:"green_yellow_mask"`
}

type MatchState struct {
	MatchID      uuid.UUID     `json:"match_id"`
	Mode         game.Mode     `json:"mode"`
	RoundSeconds int           `json:"round_seconds"`
	TargetWord   string        `json:"target_word"`
	StartedAt    time.Time     `json:"started_at"`
	EndsAt       *time.Time    `json:"ends_at,omitempty"`
	Finished     bool          `json:"finished"`
	Players      []PlayerState `json:"players"`
	RNGState1    uint64        `json:"rng_state_1"`
	RNGState2    uint64        `json:"rng_state_2"`
}

func (s *MatchState) findPlayer(id uuid.UUID) *PlayerState {
	for i := range s.Players {
		if s.Players[i].UserID == id {
			return &s.Players[i]
		}
	}
	return nil
}

func (s *MatchState) allActivePlayersFinished() bool {
	if len(s.Players) == 0 {
		return true
	}
	for i := range s.Players {
		p := &s.Players[i]
		if !p.Forfeited && !p.Finished {
			return false
		}
	}
	return true
}

func (s *MatchState) nextTickAt() *time.Time {
	if s.Finished || s.EndsAt == nil {
		return nil
	}
	t := *s.EndsAt
	return &t
}

func asMatchState(state game.State) (*MatchState, error) {
	st, ok := state.(*MatchState)
	if !ok || st == nil {
		return nil, fmt.Errorf("invalid wordle match state type %T", state)
	}
	return st, nil
}

// marshalMatchState implements Plugin.MarshalState for Wordle match state.
func marshalMatchState(state game.State) ([]byte, error) {
	st, err := asMatchState(state)
	if err != nil {
		return nil, err
	}
	return json.Marshal(st)
}

// unmarshalMatchState implements Plugin.UnmarshalState for Wordle match state.
func unmarshalMatchState(data []byte) (game.State, error) {
	var st MatchState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("unmarshal wordle state: %w", err)
	}
	return &st, nil
}
