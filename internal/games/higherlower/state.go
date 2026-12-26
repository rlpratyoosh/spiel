package higherlower

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

const (
	PhasePlaying  = "playing"
	PhaseReveal   = "reveal"
	PhaseFinished = "finished"
)

type ItemSnapshot struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Subtitle string  `json:"subtitle"`
	Value    float64 `json:"value"`
}

type RoundPair struct {
	DeckID      string       `json:"deck_id"`
	DeckTitle   string       `json:"deck_title"`
	MetricLabel string       `json:"metric_label"`
	Unit        string       `json:"unit"`
	ItemA       ItemSnapshot `json:"item_a"`
	ItemB       ItemSnapshot `json:"item_b"`
}

type PlayerPick struct {
	Choice     string `json:"choice,omitempty"`
	ElapsedMs  int64  `json:"elapsed_ms"`
	Correct    bool   `json:"correct"`
	Points     int    `json:"points"`
	SpeedBonus int    `json:"speed_bonus"`
	Locked     bool   `json:"locked"`
	TimedOut   bool   `json:"timed_out"`
}

type PlayerState struct {
	UserID                uuid.UUID   `json:"user_id"`
	DisplayName           string      `json:"display_name"`
	AvatarColor           string      `json:"avatar_color"`
	Eliminated            bool        `json:"eliminated"`
	Forfeited             bool        `json:"forfeited"`
	RoundsSurvived        int         `json:"rounds_survived"`
	TotalScore            int         `json:"total_score"`
	CorrectPicks          int         `json:"correct_picks"`
	TotalCorrectElapsedMs int64       `json:"total_correct_elapsed_ms"`
	CumulativeSpeedBonus  int         `json:"cumulative_speed_bonus"`
	CurrentChain          int         `json:"current_chain"`
	BestChain             int         `json:"best_chain"`
	LastCorrect           bool        `json:"last_correct"`
	RoundPick             *PlayerPick `json:"round_pick,omitempty"`
}

type MatchState struct {
	MatchID        uuid.UUID           `json:"match_id"`
	Mode           game.Mode           `json:"mode"`
	Variant        string              `json:"variant"`
	DeckFilter     string              `json:"deck_filter"`
	RoundMs        int                 `json:"round_ms"`
	TotalRounds    int                 `json:"total_rounds"`
	RoundNumber    int                 `json:"round_number"`
	Phase          string              `json:"phase"`
	RoundStartedAt time.Time           `json:"round_started_at"`
	PhaseEndsAt    *time.Time          `json:"phase_ends_at,omitempty"`
	CurrentPair    RoundPair           `json:"current_pair"`
	UsedByDeck     map[string][]string `json:"used_by_deck"`
	Finished       bool                `json:"finished"`
	Players        []PlayerState       `json:"players"`
	RNGState1      uint64              `json:"rng_state_1"`
	RNGState2      uint64              `json:"rng_state_2"`
}

func (s *MatchState) findPlayer(id uuid.UUID) *PlayerState {
	for i := range s.Players {
		if s.Players[i].UserID == id {
			return &s.Players[i]
		}
	}
	return nil
}

func (s *MatchState) alivePlayersCount() int {
	count := 0
	for i := range s.Players {
		if !s.Players[i].Eliminated && !s.Players[i].Forfeited {
			count++
		}
	}
	return count
}

func (s *MatchState) allActivePlayersLocked() bool {
	for i := range s.Players {
		p := &s.Players[i]
		if p.Eliminated || p.Forfeited {
			continue
		}
		if p.RoundPick == nil || !p.RoundPick.Locked {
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
		return nil, fmt.Errorf("invalid higherlower match state type %T", state)
	}
	return st, nil
}

// marshalMatchState implements serialization for Plugin.MarshalState.
func marshalMatchState(state game.State) ([]byte, error) {
	st, err := asMatchState(state)
	if err != nil {
		return nil, err
	}
	return json.Marshal(st)
}

// unmarshalMatchState implements deserialization for Plugin.UnmarshalState.
func unmarshalMatchState(data []byte) (game.State, error) {
	var st MatchState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("unmarshal higherlower state: %w", err)
	}
	if st.UsedByDeck == nil {
		st.UsedByDeck = make(map[string][]string)
	}
	return &st, nil
}
