package krillion

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

// RoundResultView contains strictly spoiler-free per-round outcome fields.
// It never exposes canonical IDs, canonical names, aliases, answer pools,
// or other players' submitted text.
type RoundResultView struct {
	Round     int    `json:"round"`
	Locked    bool   `json:"locked"`
	TierName  string `json:"tier_name,omitempty"`
	Points    int    `json:"points,omitempty"`
	DepthM    int    `json:"depth_m,omitempty"`
	Collision bool   `json:"collision,omitempty"`
}

type PlayerView struct {
	UserID            uuid.UUID         `json:"user_id"`
	DisplayName       string            `json:"display_name"`
	AvatarColor       string            `json:"avatar_color"`
	Forfeited         bool              `json:"forfeited"`
	Locked            bool              `json:"locked"`
	AttemptsUsed      int               `json:"attempts_used,omitempty"`
	AttemptsRemaining int               `json:"attempts_remaining,omitempty"`
	SubmittedText     string            `json:"submitted_text,omitempty"`
	TierName          string            `json:"tier_name,omitempty"`
	Points            int               `json:"points,omitempty"`
	DepthM            int               `json:"depth_m,omitempty"`
	Collision         bool              `json:"collision,omitempty"`
	TotalScore        int               `json:"total_score"`
	TotalDepthM       int               `json:"total_depth_m"`
	History           []RoundResultView `json:"history"`
}

type MatchView struct {
	Mode           game.Mode    `json:"mode"`
	Phase          Phase        `json:"phase"`
	PhaseEndsAt    *time.Time   `json:"phase_ends_at,omitempty"`
	CurrentRound   int          `json:"current_round"`
	TotalRounds    int          `json:"total_rounds"`
	PromptText     string       `json:"prompt_text"`
	PreviewSeconds int          `json:"preview_seconds"`
	RoundSeconds   int          `json:"round_seconds"`
	MaxAttempts    int          `json:"max_attempts"`
	Finished       bool         `json:"finished"`
	Players        []PlayerView `json:"players"`
}

func buildView(st *MatchState, viewerID uuid.UUID) (json.RawMessage, error) {
	roundIdx := st.CurrentRound
	if roundIdx >= len(st.PromptTexts) && len(st.PromptTexts) > 0 {
		roundIdx = len(st.PromptTexts) - 1
	}
	promptText := ""
	if roundIdx >= 0 && roundIdx < len(st.PromptTexts) {
		promptText = st.PromptTexts[roundIdx]
	}

	isRevealed := st.Phase == PhaseReveal || st.Phase == PhaseFinished
	completedRounds := st.CurrentRound
	if isRevealed {
		completedRounds = st.CurrentRound + 1
	}
	if completedRounds > len(st.PromptIDs) {
		completedRounds = len(st.PromptIDs)
	}

	players := make([]PlayerView, len(st.Players))
	for i := range st.Players {
		p := &st.Players[i]
		isSelf := viewerID != uuid.Nil && p.UserID == viewerID

		pv := PlayerView{
			UserID:      p.UserID,
			DisplayName: p.DisplayName,
			AvatarColor: p.AvatarColor,
			Forfeited:   p.Forfeited,
			TotalScore:  p.TotalScore,
			TotalDepthM: p.TotalScore * 10,
			History:     make([]RoundResultView, 0, completedRounds),
		}

		if roundIdx >= 0 && roundIdx < len(p.Rounds) {
			cur := p.Rounds[roundIdx]
			pv.Locked = cur.Locked
			if isSelf {
				pv.AttemptsUsed = cur.Attempts
				rem := MaxAttempts - cur.Attempts
				if rem < 0 {
					rem = 0
				}
				pv.AttemptsRemaining = rem
				if cur.Locked && cur.RawInput != "" {
					pv.SubmittedText = cur.RawInput
				}
			}
			if isRevealed {
				if cur.Matched {
					pv.TierName = TierDisplayName(cur.Tier)
				} else {
					pv.TierName = "Miss"
				}
				pv.Points = cur.Points
				pv.DepthM = cur.DepthM
				pv.Collision = cur.Collision
			}
		}

		for r := 0; r < completedRounds && r < len(p.Rounds); r++ {
			sub := p.Rounds[r]
			tierName := "Miss"
			if sub.Matched {
				tierName = TierDisplayName(sub.Tier)
			}
			pv.History = append(pv.History, RoundResultView{
				Round:     r,
				Locked:    sub.Locked,
				TierName:  tierName,
				Points:    sub.Points,
				DepthM:    sub.DepthM,
				Collision: sub.Collision,
			})
		}

		players[i] = pv
	}

	view := MatchView{
		Mode:           st.Mode,
		Phase:          st.Phase,
		PhaseEndsAt:    st.nextTickAt(),
		CurrentRound:   roundIdx,
		TotalRounds:    len(st.PromptIDs),
		PromptText:     promptText,
		PreviewSeconds: st.PreviewSeconds,
		RoundSeconds:   st.RoundSeconds,
		MaxAttempts:    MaxAttempts,
		Finished:       st.Finished,
		Players:        players,
	}

	return json.Marshal(view)
}
