package wordle

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

type OwnGuessView struct {
	Word  string       `json:"word"`
	Tiles [5]TileState `json:"tiles"`
}

type OwnBoardView struct {
	UserID          uuid.UUID      `json:"user_id"`
	Guesses         []OwnGuessView `json:"guesses"`
	GuessesUsed     int            `json:"guesses_used"`
	MaxGuesses      int            `json:"max_guesses"`
	Solved          bool           `json:"solved"`
	Failed          bool           `json:"failed"`
	Finished        bool           `json:"finished"`
	SolveDurationMs int64          `json:"solve_duration_ms,omitempty"`
}

// OpponentBoardView intentionally exposes only tile colors and status flags,
// never opponent letters, words, or the target word.
type OpponentBoardView struct {
	UserID      uuid.UUID      `json:"user_id"`
	DisplayName string         `json:"display_name"`
	AvatarColor string         `json:"avatar_color"`
	Rows        [][5]TileState `json:"rows"`
	GuessesUsed int            `json:"guesses_used"`
	Solved      bool           `json:"solved"`
	Failed      bool           `json:"failed"`
	Forfeited   bool           `json:"forfeited"`
	Finished    bool           `json:"finished"`
}

type MatchView struct {
	Mode         game.Mode           `json:"mode"`
	RoundSeconds int                 `json:"round_seconds"`
	StartedAt    time.Time           `json:"started_at"`
	EndsAt       *time.Time          `json:"ends_at,omitempty"`
	Finished     bool                `json:"finished"`
	MaxGuesses   int                 `json:"max_guesses"`
	TargetWord   string              `json:"target_word,omitempty"`
	Self         *OwnBoardView       `json:"self,omitempty"`
	Opponents    []OpponentBoardView `json:"opponents"`
}

func buildView(st *MatchState, viewerID uuid.UUID) (json.RawMessage, error) {
	view := MatchView{
		Mode:         st.Mode,
		RoundSeconds: st.RoundSeconds,
		StartedAt:    st.StartedAt,
		EndsAt:       st.nextTickAt(),
		Finished:     st.Finished,
		MaxGuesses:   MaxGuesses,
		Opponents:    make([]OpponentBoardView, 0, len(st.Players)),
	}

	revealTarget := st.Finished

	if viewerID != uuid.Nil {
		if self := st.findPlayer(viewerID); self != nil {
			if self.Forfeited && !st.Finished {
				// Forfeited players are treated as spectators while match is in progress.
				revealTarget = false
			} else {
				ownGuesses := make([]OwnGuessView, len(self.Guesses))
				for i, g := range self.Guesses {
					ownGuesses[i] = OwnGuessView{
						Word:  g.Word,
						Tiles: g.Tiles,
					}
				}
				view.Self = &OwnBoardView{
					UserID:          self.UserID,
					Guesses:         ownGuesses,
					GuessesUsed:     len(self.Guesses),
					MaxGuesses:      MaxGuesses,
					Solved:          self.Solved,
					Failed:          self.Failed,
					Finished:        self.Finished,
					SolveDurationMs: self.SolveDurationMs,
				}
				if self.Finished {
					revealTarget = true
				}
			}
		}
	}

	for i := range st.Players {
		p := &st.Players[i]
		if viewerID != uuid.Nil && p.UserID == viewerID && !p.Forfeited {
			continue
		}
		rows := make([][5]TileState, len(p.Guesses))
		for j, g := range p.Guesses {
			rows[j] = g.Tiles
		}
		view.Opponents = append(view.Opponents, OpponentBoardView{
			UserID:      p.UserID,
			DisplayName: p.DisplayName,
			AvatarColor: p.AvatarColor,
			Rows:        rows,
			GuessesUsed: len(p.Guesses),
			Solved:      p.Solved,
			Failed:      p.Failed,
			Forfeited:   p.Forfeited,
			Finished:    p.Finished,
		})
	}

	if revealTarget {
		view.TargetWord = st.TargetWord
	}

	return json.Marshal(view)
}
