package wordbomb

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

type PlayerView struct {
	UserID             uuid.UUID `json:"user_id"`
	DisplayName        string    `json:"display_name"`
	AvatarColor        string    `json:"avatar_color"`
	Lives              int       `json:"lives"`
	Eliminated         bool      `json:"eliminated"`
	Forfeited          bool      `json:"forfeited"`
	AcceptedWords      int       `json:"accepted_words"`
	CurrentStreak      int       `json:"current_streak"`
	BestWordStreak     int       `json:"best_word_streak"`
	Checklist          []string  `json:"checklist"`
	ChecklistRemaining []string  `json:"checklist_remaining"`
	TypingDraft        string    `json:"typing_draft"`
}

type MatchView struct {
	Mode           game.Mode    `json:"mode"`
	StartingLives  int          `json:"starting_lives"`
	InitialFuseMs  int          `json:"initial_fuse_ms"`
	Difficulty     string       `json:"difficulty"`
	AlphabetMode   string       `json:"alphabet_mode"`
	ActivePlayerID *uuid.UUID   `json:"active_player_id,omitempty"`
	TurnOrder      []uuid.UUID  `json:"turn_order"`
	TurnIndex      int          `json:"turn_index"`
	Fragment       string       `json:"fragment"`
	FuseMs         int          `json:"fuse_ms"`
	TurnStartedAt  time.Time    `json:"turn_started_at"`
	TurnEndsAt     *time.Time   `json:"turn_ends_at,omitempty"`
	UsedCount      int          `json:"used_count"`
	Finished       bool         `json:"finished"`
	Players        []PlayerView `json:"players"`
}

func buildView(st *MatchState, _ uuid.UUID) (json.RawMessage, error) {
	alpha := alphabetForMode(st.AlphabetMode)
	players := make([]PlayerView, len(st.Players))
	for i, pl := range st.Players {
		lit := make([]string, 0, len(alpha))
		rem := make([]string, 0, len(alpha))
		for j := 0; j < len(alpha); j++ {
			ch := alpha[j]
			bit := uint32(1) << uint(ch-'a')
			if pl.ChecklistMask&bit != 0 {
				lit = append(lit, string(ch))
			} else {
				rem = append(rem, string(ch))
			}
		}
		players[i] = PlayerView{
			UserID:             pl.UserID,
			DisplayName:        pl.DisplayName,
			AvatarColor:        pl.AvatarColor,
			Lives:              pl.Lives,
			Eliminated:         pl.Eliminated,
			Forfeited:          pl.Forfeited,
			AcceptedWords:      pl.AcceptedWords,
			CurrentStreak:      pl.CurrentStreak,
			BestWordStreak:     pl.BestWordStreak,
			Checklist:          lit,
			ChecklistRemaining: rem,
			TypingDraft:        pl.TypingDraft,
		}
	}

	var activeID *uuid.UUID
	if !st.Finished {
		if ap := st.activePlayer(); ap != nil && !ap.Eliminated && !ap.Forfeited {
			id := ap.UserID
			activeID = &id
		}
	}

	turnOrder := make([]uuid.UUID, len(st.TurnOrder))
	copy(turnOrder, st.TurnOrder)

	view := MatchView{
		Mode:           st.Mode,
		StartingLives:  st.StartingLives,
		InitialFuseMs:  st.InitialFuseMs,
		Difficulty:     st.Difficulty,
		AlphabetMode:   st.AlphabetMode,
		ActivePlayerID: activeID,
		TurnOrder:      turnOrder,
		TurnIndex:      st.TurnIndex,
		Fragment:       st.CurrentFragment,
		FuseMs:         st.FuseMs,
		TurnStartedAt:  st.TurnStartedAt,
		TurnEndsAt:     st.nextTickAt(),
		UsedCount:      len(st.UsedWords),
		Finished:       st.Finished,
		Players:        players,
	}

	return json.Marshal(view)
}
