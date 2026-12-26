package krillion

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"spiel/internal/dataset"
	"spiel/internal/game"
)

type Phase string

const (
	PhasePreview  Phase = "preview"
	PhaseActive   Phase = "active"
	PhaseReveal   Phase = "reveal"
	PhaseFinished Phase = "finished"
)

type RoundSubmission struct {
	Locked        bool                 `json:"locked"`
	Matched       bool                 `json:"matched"`
	CanonicalID   string               `json:"canonical_id,omitempty"`
	Tier          dataset.KrillionTier `json:"tier,omitempty"`
	BasePoints    int                  `json:"base_points"`
	Points        int                  `json:"points"`
	DepthM        int                  `json:"depth_m"`
	Collision     bool                 `json:"collision"`
	RawInput      string               `json:"raw_input,omitempty"`
	Attempts      int                  `json:"attempts"`
	LastAttemptAt *time.Time           `json:"last_attempt_at,omitempty"`
}

type PlayerState struct {
	UserID         uuid.UUID         `json:"user_id"`
	DisplayName    string            `json:"display_name"`
	AvatarColor    string            `json:"avatar_color"`
	Forfeited      bool              `json:"forfeited"`
	TotalScore     int               `json:"total_score"`
	NonMissRounds  int               `json:"non_miss_rounds"`
	BestRoundScore int               `json:"best_round_score"`
	Rounds         []RoundSubmission `json:"rounds"`
}

type MatchState struct {
	MatchID        uuid.UUID     `json:"match_id"`
	Mode           game.Mode     `json:"mode"`
	PreviewSeconds int           `json:"preview_seconds"`
	RoundSeconds   int           `json:"round_seconds"`
	PromptIDs      []string      `json:"prompt_ids"`
	PromptTexts    []string      `json:"prompt_texts"`
	CurrentRound   int           `json:"current_round"`
	Phase          Phase         `json:"phase"`
	PhaseEndsAt    *time.Time    `json:"phase_ends_at,omitempty"`
	Finished       bool          `json:"finished"`
	Players        []PlayerState `json:"players"`
	RNGState1      uint64        `json:"rng_state_1"`
	RNGState2      uint64        `json:"rng_state_2"`
}

func (s *MatchState) findPlayer(id uuid.UUID) *PlayerState {
	for i := range s.Players {
		if s.Players[i].UserID == id {
			return &s.Players[i]
		}
	}
	return nil
}

func (s *MatchState) allActivePlayersLocked() bool {
	if s.CurrentRound < 0 || s.CurrentRound >= len(s.PromptIDs) {
		return true
	}
	for i := range s.Players {
		p := &s.Players[i]
		if !p.Forfeited && !p.Rounds[s.CurrentRound].Locked {
			return false
		}
	}
	return true
}

func (s *MatchState) allPlayersForfeited() bool {
	for i := range s.Players {
		if !s.Players[i].Forfeited {
			return false
		}
	}
	return true
}

func (s *MatchState) nextTickAt() *time.Time {
	if s.Finished || s.PhaseEndsAt == nil {
		return nil
	}
	t := *s.PhaseEndsAt
	return &t
}

func asMatchState(state game.State) (*MatchState, error) {
	st, ok := state.(*MatchState)
	if !ok || st == nil {
		return nil, fmt.Errorf("invalid krillion match state type %T", state)
	}
	return st, nil
}

func marshalMatchState(state game.State) ([]byte, error) {
	st, err := asMatchState(state)
	if err != nil {
		return nil, err
	}
	return json.Marshal(st)
}

func unmarshalMatchState(data []byte) (game.State, error) {
	var st MatchState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("unmarshal krillion state: %w", err)
	}
	return &st, nil
}
