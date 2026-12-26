package higherlower

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

type ItemView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Subtitle string   `json:"subtitle"`
	Value    *float64 `json:"value,omitempty"`
}

type PairView struct {
	DeckID      string   `json:"deck_id"`
	DeckTitle   string   `json:"deck_title"`
	MetricLabel string   `json:"metric_label"`
	Unit        string   `json:"unit"`
	ItemA       ItemView `json:"item_a"`
	ItemB       ItemView `json:"item_b"`
}

type PlayerPickView struct {
	Choice     string `json:"choice,omitempty"`
	ElapsedMs  int64  `json:"elapsed_ms,omitempty"`
	Correct    *bool  `json:"correct,omitempty"`
	Points     *int   `json:"points,omitempty"`
	SpeedBonus *int   `json:"speed_bonus,omitempty"`
	Locked     bool   `json:"locked"`
	TimedOut   bool   `json:"timed_out,omitempty"`
}

type PlayerView struct {
	UserID                uuid.UUID       `json:"user_id"`
	DisplayName           string          `json:"display_name"`
	AvatarColor           string          `json:"avatar_color"`
	Eliminated            bool            `json:"eliminated"`
	Forfeited             bool            `json:"forfeited"`
	RoundsSurvived        int             `json:"rounds_survived"`
	TotalScore            int             `json:"total_score"`
	CorrectPicks          int             `json:"correct_picks"`
	TotalCorrectElapsedMs int64           `json:"total_correct_elapsed_ms"`
	CumulativeSpeedBonus  int             `json:"cumulative_speed_bonus"`
	CurrentChain          int             `json:"current_chain"`
	BestChain             int             `json:"best_chain"`
	RoundPick             *PlayerPickView `json:"round_pick,omitempty"`
}

type MatchView struct {
	Mode           game.Mode    `json:"mode"`
	Variant        string       `json:"variant"`
	DeckFilter     string       `json:"deck_filter"`
	RoundMs        int          `json:"round_ms"`
	TotalRounds    int          `json:"total_rounds"`
	RoundNumber    int          `json:"round_number"`
	Phase          string       `json:"phase"`
	RoundStartedAt time.Time    `json:"round_started_at"`
	PhaseEndsAt    *time.Time   `json:"phase_ends_at,omitempty"`
	Pair           PairView     `json:"pair"`
	Finished       bool         `json:"finished"`
	Players        []PlayerView `json:"players"`
}

func buildView(st *MatchState, viewerID uuid.UUID) (json.RawMessage, error) {
	reveal := st.Phase == PhaseReveal || st.Phase == PhaseFinished || st.Finished

	valA := st.CurrentPair.ItemA.Value
	itemB := ItemView{
		ID:       st.CurrentPair.ItemB.ID,
		Name:     st.CurrentPair.ItemB.Name,
		Subtitle: st.CurrentPair.ItemB.Subtitle,
	}
	if reveal {
		valB := st.CurrentPair.ItemB.Value
		itemB.Value = &valB
	}

	pair := PairView{
		DeckID:      st.CurrentPair.DeckID,
		DeckTitle:   st.CurrentPair.DeckTitle,
		MetricLabel: st.CurrentPair.MetricLabel,
		Unit:        st.CurrentPair.Unit,
		ItemA: ItemView{
			ID:       st.CurrentPair.ItemA.ID,
			Name:     st.CurrentPair.ItemA.Name,
			Subtitle: st.CurrentPair.ItemA.Subtitle,
			Value:    &valA,
		},
		ItemB: itemB,
	}

	players := make([]PlayerView, len(st.Players))
	for i, pl := range st.Players {
		pv := PlayerView{
			UserID:                pl.UserID,
			DisplayName:           pl.DisplayName,
			AvatarColor:           pl.AvatarColor,
			Eliminated:            pl.Eliminated,
			Forfeited:             pl.Forfeited,
			RoundsSurvived:        pl.RoundsSurvived,
			TotalScore:            pl.TotalScore,
			CorrectPicks:          pl.CorrectPicks,
			TotalCorrectElapsedMs: pl.TotalCorrectElapsedMs,
			CumulativeSpeedBonus:  pl.CumulativeSpeedBonus,
			CurrentChain:          pl.CurrentChain,
			BestChain:             pl.BestChain,
		}
		if pl.RoundPick != nil {
			pickView := &PlayerPickView{
				Locked: pl.RoundPick.Locked,
			}
			if reveal || (viewerID != uuid.Nil && pl.UserID == viewerID) {
				pickView.Choice = pl.RoundPick.Choice
			}
			if reveal {
				c := pl.RoundPick.Correct
				pts := pl.RoundPick.Points
				sb := pl.RoundPick.SpeedBonus
				pickView.ElapsedMs = pl.RoundPick.ElapsedMs
				pickView.Correct = &c
				pickView.Points = &pts
				pickView.SpeedBonus = &sb
				pickView.TimedOut = pl.RoundPick.TimedOut
			}
			pv.RoundPick = pickView
		}
		players[i] = pv
	}

	view := MatchView{
		Mode:           st.Mode,
		Variant:        st.Variant,
		DeckFilter:     st.DeckFilter,
		RoundMs:        st.RoundMs,
		TotalRounds:    st.TotalRounds,
		RoundNumber:    st.RoundNumber,
		Phase:          st.Phase,
		RoundStartedAt: st.RoundStartedAt,
		PhaseEndsAt:    st.nextTickAt(),
		Pair:           pair,
		Finished:       st.Finished,
		Players:        players,
	}

	return json.Marshal(view)
}
