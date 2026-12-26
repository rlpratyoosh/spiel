package wordbomb

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

type PlayerState struct {
	UserID           uuid.UUID `json:"user_id"`
	DisplayName      string    `json:"display_name"`
	AvatarColor      string    `json:"avatar_color"`
	Lives            int       `json:"lives"`
	Eliminated       bool      `json:"eliminated"`
	EliminatedAtTurn int       `json:"eliminated_at_turn"`
	Forfeited        bool      `json:"forfeited"`
	AcceptedWords    int       `json:"accepted_words"`
	CurrentStreak    int       `json:"current_streak"`
	BestWordStreak   int       `json:"best_word_streak"`
	ChecklistMask    uint32    `json:"checklist_mask"`
	TypingDraft      string    `json:"typing_draft"`
}

type MatchState struct {
	MatchID         uuid.UUID       `json:"match_id"`
	Mode            game.Mode       `json:"mode"`
	StartingLives   int             `json:"starting_lives"`
	InitialFuseMs   int             `json:"initial_fuse_ms"`
	Difficulty      string          `json:"difficulty"`
	MinCandidates   int             `json:"min_candidates"`
	AlphabetMode    string          `json:"alphabet_mode"`
	TurnOrder       []uuid.UUID     `json:"turn_order"`
	ActivePos       int             `json:"active_pos"`
	TurnIndex       int             `json:"turn_index"`
	CurrentFragment string          `json:"current_fragment"`
	FuseMs          int             `json:"fuse_ms"`
	TurnStartedAt   time.Time       `json:"turn_started_at"`
	TurnEndsAt      *time.Time      `json:"turn_ends_at,omitempty"`
	UsedWords       map[string]bool `json:"used_words"`
	Exhausted       bool            `json:"exhausted,omitempty"`
	Finished        bool            `json:"finished"`
	Players         []PlayerState   `json:"players"`
	RNGState1       uint64          `json:"rng_state_1"`
	RNGState2       uint64          `json:"rng_state_2"`
}

func (s *MatchState) findPlayer(id uuid.UUID) *PlayerState {
	for i := range s.Players {
		if s.Players[i].UserID == id {
			return &s.Players[i]
		}
	}
	return nil
}

func (s *MatchState) activePlayer() *PlayerState {
	if len(s.TurnOrder) == 0 || s.ActivePos < 0 || s.ActivePos >= len(s.TurnOrder) {
		return nil
	}
	return s.findPlayer(s.TurnOrder[s.ActivePos])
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

func (s *MatchState) usedSet() map[string]struct{} {
	set := make(map[string]struct{}, len(s.UsedWords))
	for w, used := range s.UsedWords {
		if used {
			set[w] = struct{}{}
		}
	}
	return set
}

func (s *MatchState) nextTickAt() *time.Time {
	if s.Finished || s.TurnEndsAt == nil {
		return nil
	}
	t := *s.TurnEndsAt
	return &t
}

func asMatchState(state game.State) (*MatchState, error) {
	st, ok := state.(*MatchState)
	if !ok || st == nil {
		return nil, fmt.Errorf("invalid wordbomb match state type %T", state)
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
		return nil, fmt.Errorf("unmarshal wordbomb state: %w", err)
	}
	if st.UsedWords == nil {
		st.UsedWords = make(map[string]bool)
	}
	return &st, nil
}
