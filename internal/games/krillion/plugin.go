package krillion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/dataset"
	"spiel/internal/game"
)

const (
	ActionSubmitAnswer = "submit_answer"
	ActionNextRound    = "next_round"

	EventInvalidAnswer = "invalid_answer"
	EventRateLimited   = "rate_limited"
	EventRoundReveal   = "round_reveal"
	EventRoundAdvance  = "round_advance"
	EventMatchEnd      = "match_end"
)

type Plugin struct {
	ds *dataset.KrillionData
}

var _ game.Plugin = (*Plugin)(nil)

func New(ds *dataset.KrillionData) *Plugin {
	return &Plugin{ds: ds}
}

func (p *Plugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:                "krillion",
		Name:                "Krillion",
		Tagline:             "Dive deeper with rare valid answers across seven prompts.",
		MinPlayers:          2,
		MaxPlayers:          12,
		SupportsSolo:        true,
		SupportsDaily:       true,
		SoloHasWinCondition: true,
		ThemeSlug:           "krillion",
	}
}

func (p *Plugin) ConfigSchema() []game.ConfigField {
	return configSchema()
}

func (p *Plugin) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	_, normalized, err := parseAndValidateConfig(raw)
	return normalized, err
}

func (p *Plugin) NewMatch(ctx game.MatchInitContext) (game.Transition, error) {
	if p.ds == nil || len(p.ds.Prompts) < TotalPrompts {
		return game.Transition{}, fmt.Errorf("krillion dataset must contain at least %d prompts", TotalPrompts)
	}

	// ModeDaily strictly ignores client-supplied config to ensure uniform defaults.
	cfg := defaultConfig()
	if ctx.Mode != game.ModeDaily {
		parsed, _, err := parseAndValidateConfig(ctx.Config)
		if err != nil {
			return game.Transition{}, err
		}
		cfg = parsed
	}

	seed1 := uint64(ctx.Seed)
	seed2 := uint64(ctx.Seed) ^ 0x9e3779b97f4a7c15
	pcg := rand.NewPCG(seed1, seed2)
	rng := rand.New(pcg)

	selected := p.selectPrompts(ctx.Mode, ctx.SeenIDs, rng)
	promptIDs := make([]string, len(selected))
	promptTexts := make([]string, len(selected))
	for i, pr := range selected {
		promptIDs[i] = pr.ID
		promptTexts[i] = pr.Text
	}

	rngState1 := rng.Uint64()
	rngState2 := rng.Uint64()

	players := make([]PlayerState, len(ctx.Players))
	for i, pl := range ctx.Players {
		players[i] = PlayerState{
			UserID:      pl.UserID,
			DisplayName: pl.DisplayName,
			AvatarColor: pl.AvatarColor,
			Rounds:      make([]RoundSubmission, len(promptIDs)),
		}
	}

	phase := PhasePreview
	var endsAt time.Time
	if cfg.PreviewSeconds > 0 {
		endsAt = ctx.Now.Add(time.Duration(cfg.PreviewSeconds) * time.Second)
	} else {
		phase = PhaseActive
		endsAt = ctx.Now.Add(time.Duration(cfg.RoundSeconds) * time.Second)
	}

	st := &MatchState{
		MatchID:        ctx.MatchID,
		Mode:           ctx.Mode,
		PreviewSeconds: cfg.PreviewSeconds,
		RoundSeconds:   cfg.RoundSeconds,
		PromptIDs:      promptIDs,
		PromptTexts:    promptTexts,
		CurrentRound:   0,
		Phase:          phase,
		PhaseEndsAt:    &endsAt,
		Finished:       false,
		Players:        players,
		RNGState1:      rngState1,
		RNGState2:      rngState2,
	}

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
	}, nil
}

func (p *Plugin) selectPrompts(mode game.Mode, seenIDs []string, rng *rand.Rand) []dataset.KrillionPrompt {
	// Ensure deterministic prompt ordering by ID ascending before seeded selection.
	sorted := make([]dataset.KrillionPrompt, len(p.ds.Prompts))
	copy(sorted, p.ds.Prompts)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].ID < sorted[j].ID
	})

	pool := sorted
	if mode == game.ModeSolo && len(seenIDs) > 0 {
		seen := make(map[string]struct{}, len(seenIDs))
		for _, id := range seenIDs {
			seen[strings.TrimSpace(id)] = struct{}{}
		}
		available := make([]dataset.KrillionPrompt, 0, len(sorted))
		for _, pr := range sorted {
			if _, ok := seen[pr.ID]; !ok {
				available = append(available, pr)
			}
		}
		if len(available) >= TotalPrompts {
			pool = available
		}
	}

	perm := rng.Perm(len(pool))
	out := make([]dataset.KrillionPrompt, TotalPrompts)
	for i := 0; i < TotalPrompts; i++ {
		out[i] = pool[perm[i]]
	}
	return out
}

type submitAnswerPayload struct {
	Answer string `json:"answer"`
}

type invalidAnswerEvent struct {
	Reason            string `json:"reason"`
	AttemptsRemaining int    `json:"attempts_remaining,omitempty"`
}

type rateLimitedEvent struct {
	RetryAfterMs int64 `json:"retry_after_ms"`
}

func privateEvent(playerID uuid.UUID, eventType string, payload any) game.RoomEvent {
	raw, _ := json.Marshal(payload)
	uid := playerID
	return game.RoomEvent{
		Type:         eventType,
		Payload:      raw,
		TargetUserID: &uid,
	}
}

func (p *Plugin) HandleAction(state game.State, playerID uuid.UUID, action game.Action, now time.Time) (game.Transition, error) {
	st, err := asMatchState(state)
	if err != nil {
		return game.Transition{}, err
	}
	if st.Finished {
		return game.Transition{State: st, NextTickAt: nil, Finished: true}, nil
	}

	switch action.Type {
	case ActionSubmitAnswer:
		return p.handleSubmitAnswer(st, playerID, action.Payload, now)
	case ActionNextRound:
		return p.handleNextRound(st, playerID, now)
	default:
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, apperr.New(apperr.CodeInvalidRequest, "unsupported krillion action")
	}
}

func (p *Plugin) handleSubmitAnswer(st *MatchState, playerID uuid.UUID, rawPayload json.RawMessage, now time.Time) (game.Transition, error) {
	pl := st.findPlayer(playerID)
	if pl == nil || pl.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	if st.Phase == PhasePreview {
		if st.PhaseEndsAt != nil && !now.Before(*st.PhaseEndsAt) {
			st.Phase = PhaseActive
			endsAt := now.Add(time.Duration(st.RoundSeconds) * time.Second)
			st.PhaseEndsAt = &endsAt
		} else {
			ev := privateEvent(playerID, EventInvalidAnswer, invalidAnswerEvent{Reason: "preview_phase"})
			return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
		}
	}

	if st.Phase != PhaseActive {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	if st.PhaseEndsAt != nil && !now.Before(*st.PhaseEndsAt) {
		return p.enterReveal(st, now), nil
	}

	sub := &pl.Rounds[st.CurrentRound]
	if sub.Locked {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	var payload submitAnswerPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		ev := privateEvent(playerID, EventInvalidAnswer, invalidAnswerEvent{Reason: "invalid_format"})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	// Reject raw answers exceeding 120 UTF-8 bytes before normalization/matching,
	// without consuming an attempt.
	if len(payload.Answer) > MaxRawAnswerBytes {
		ev := privateEvent(playerID, EventInvalidAnswer, invalidAnswerEvent{Reason: "too_long"})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	if sub.LastAttemptAt != nil {
		elapsed := now.Sub(*sub.LastAttemptAt)
		if elapsed < SubmissionCooldown {
			retryMs := (SubmissionCooldown - elapsed).Milliseconds()
			if retryMs < 1 {
				retryMs = 1
			}
			ev := privateEvent(playerID, EventRateLimited, rateLimitedEvent{RetryAfterMs: retryMs})
			return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
		}
	}

	attemptAt := now
	sub.LastAttemptAt = &attemptAt
	sub.Attempts++

	if p.ds == nil {
		return game.Transition{}, fmt.Errorf("krillion dataset is nil")
	}
	promptID := st.PromptIDs[st.CurrentRound]
	prompt, ok := p.ds.PromptsByID[promptID]
	if !ok {
		return game.Transition{}, fmt.Errorf("krillion prompt %q not found in dataset", promptID)
	}

	cand, matched := MatchAnswer(prompt, payload.Answer)
	if !matched {
		rem := MaxAttempts - sub.Attempts
		if rem < 0 {
			rem = 0
		}
		if sub.Attempts >= MaxAttempts {
			sub.Locked = true
		}
		ev := privateEvent(playerID, EventInvalidAnswer, invalidAnswerEvent{
			Reason:            "not_found",
			AttemptsRemaining: rem,
		})
		if st.allActivePlayersLocked() {
			tr := p.enterReveal(st, now)
			tr.Events = append([]game.RoomEvent{ev}, tr.Events...)
			return tr, nil
		}
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	sub.Locked = true
	sub.Matched = true
	sub.CanonicalID = cand.CanonicalID
	sub.Tier = cand.Tier
	sub.BasePoints = cand.Points
	sub.RawInput = payload.Answer

	if st.allActivePlayersLocked() {
		return p.enterReveal(st, now), nil
	}

	return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
}

func (p *Plugin) handleNextRound(st *MatchState, playerID uuid.UUID, now time.Time) (game.Transition, error) {
	if st.Mode != game.ModeSolo && st.Mode != game.ModeDaily {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	if st.Phase != PhaseReveal {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	pl := st.findPlayer(playerID)
	if pl == nil || pl.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	return p.advanceAfterReveal(st, now), nil
}

func (p *Plugin) enterReveal(st *MatchState, now time.Time) game.Transition {
	r := st.CurrentRound
	counts := make(map[string]int, len(st.Players))
	for i := range st.Players {
		pl := &st.Players[i]
		sub := &pl.Rounds[r]
		sub.Locked = true
		if pl.Forfeited {
			continue
		}
		if sub.Matched && sub.CanonicalID != "" {
			counts[sub.CanonicalID]++
		}
	}

	for i := range st.Players {
		pl := &st.Players[i]
		if pl.Forfeited {
			continue
		}
		sub := &pl.Rounds[r]
		if !sub.Matched {
			sub.Points = 0
			sub.DepthM = 0
			sub.Collision = false
			continue
		}
		pts := sub.BasePoints
		if counts[sub.CanonicalID] >= 2 {
			sub.Collision = true
			pts = sub.BasePoints / 2
		}
		sub.Points = pts
		sub.DepthM = pts * 10
		pl.TotalScore += pts
		pl.NonMissRounds++
		if pts > pl.BestRoundScore {
			pl.BestRoundScore = pts
		}
	}

	st.Phase = PhaseReveal
	endsAt := now.Add(time.Duration(RevealSeconds) * time.Second)
	st.PhaseEndsAt = &endsAt
	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     []game.RoomEvent{{Type: EventRoundReveal}},
	}
}

func (p *Plugin) advanceAfterReveal(st *MatchState, now time.Time) game.Transition {
	if st.CurrentRound+1 >= len(st.PromptIDs) {
		return p.finishMatch(st)
	}
	st.CurrentRound++
	if st.PreviewSeconds > 0 {
		st.Phase = PhasePreview
		endsAt := now.Add(time.Duration(st.PreviewSeconds) * time.Second)
		st.PhaseEndsAt = &endsAt
	} else {
		st.Phase = PhaseActive
		endsAt := now.Add(time.Duration(st.RoundSeconds) * time.Second)
		st.PhaseEndsAt = &endsAt
	}
	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     []game.RoomEvent{{Type: EventRoundAdvance}},
	}
}

func (p *Plugin) finishMatch(st *MatchState) game.Transition {
	st.Phase = PhaseFinished
	st.Finished = true
	st.PhaseEndsAt = nil
	return game.Transition{
		State:      st,
		NextTickAt: nil,
		Events:     []game.RoomEvent{{Type: EventMatchEnd}},
		Finished:   true,
	}
}

func (p *Plugin) OnTick(state game.State, now time.Time) (game.Transition, error) {
	st, err := asMatchState(state)
	if err != nil {
		return game.Transition{}, err
	}
	if st.Finished {
		return game.Transition{State: st, NextTickAt: nil, Finished: true}, nil
	}
	if st.PhaseEndsAt == nil || now.Before(*st.PhaseEndsAt) {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	switch st.Phase {
	case PhasePreview:
		st.Phase = PhaseActive
		endsAt := now.Add(time.Duration(st.RoundSeconds) * time.Second)
		st.PhaseEndsAt = &endsAt
		return game.Transition{
			State:      st,
			NextTickAt: st.nextTickAt(),
			Events:     []game.RoomEvent{{Type: EventRoundAdvance}},
		}, nil
	case PhaseActive:
		return p.enterReveal(st, now), nil
	case PhaseReveal:
		return p.advanceAfterReveal(st, now), nil
	default:
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
}

func (p *Plugin) NextTickAt(state game.State) *time.Time {
	st, err := asMatchState(state)
	if err != nil {
		return nil
	}
	return st.nextTickAt()
}

func (p *Plugin) OnPlayerDisconnect(state game.State, playerID uuid.UUID, now time.Time) (game.Transition, error) {
	st, err := asMatchState(state)
	if err != nil {
		return game.Transition{}, err
	}
	if st.Finished {
		return game.Transition{State: st, NextTickAt: nil, Finished: true}, nil
	}
	if pl := st.findPlayer(playerID); pl != nil && !pl.Forfeited {
		pl.Forfeited = true
	}
	if st.allPlayersForfeited() {
		if st.Phase == PhaseActive {
			_ = p.enterReveal(st, now)
		}
		return p.finishMatch(st), nil
	}
	if st.Phase == PhaseActive && st.allActivePlayersLocked() {
		return p.enterReveal(st, now), nil
	}
	return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
}

func (p *Plugin) OnPlayerReconnect(state game.State, playerID uuid.UUID, now time.Time) (game.Transition, error) {
	st, err := asMatchState(state)
	if err != nil {
		return game.Transition{}, err
	}
	return game.Transition{State: st, NextTickAt: st.nextTickAt(), Finished: st.Finished}, nil
}

func (p *Plugin) ViewForPlayer(state game.State, viewerID uuid.UUID) (json.RawMessage, error) {
	st, err := asMatchState(state)
	if err != nil {
		return nil, err
	}
	return buildView(st, viewerID)
}

type playerStatsJSON struct {
	TotalDepthM    int `json:"total_depth_m"`
	NonMissRounds  int `json:"non_miss_rounds"`
	BestRoundScore int `json:"best_round_score"`
}

func (p *Plugin) MatchResult(state game.State) (*game.MatchResult, bool) {
	st, err := asMatchState(state)
	if err != nil || !st.Finished {
		return nil, false
	}

	players := make([]PlayerState, len(st.Players))
	copy(players, st.Players)

	sort.SliceStable(players, func(i, j int) bool {
		a, b := players[i], players[j]
		if a.TotalScore != b.TotalScore {
			return a.TotalScore > b.TotalScore
		}
		if a.NonMissRounds != b.NonMissRounds {
			return a.NonMissRounds > b.NonMissRounds
		}
		if a.BestRoundScore != b.BestRoundScore {
			return a.BestRoundScore > b.BestRoundScore
		}
		return a.UserID.String() < b.UserID.String()
	})

	isSoloLike := st.Mode == game.ModeSolo || st.Mode == game.ModeDaily
	results := make([]game.PlayerResult, len(players))
	for i, pl := range players {
		rank := i + 1
		if i > 0 &&
			players[i-1].TotalScore == pl.TotalScore &&
			players[i-1].NonMissRounds == pl.NonMissRounds &&
			players[i-1].BestRoundScore == pl.BestRoundScore {
			rank = results[i-1].Rank
		}
		won := false
		if isSoloLike {
			won = pl.TotalScore >= SoloWinScore
		} else {
			won = rank == 1 && pl.TotalScore > 0
		}
		statsRaw, _ := json.Marshal(playerStatsJSON{
			TotalDepthM:    pl.TotalScore * 10,
			NonMissRounds:  pl.NonMissRounds,
			BestRoundScore: pl.BestRoundScore,
		})
		results[i] = game.PlayerResult{
			UserID: pl.UserID,
			Rank:   rank,
			Score:  pl.TotalScore,
			Won:    won,
			Stats:  statsRaw,
		}
	}

	usedIDs := make([]string, len(st.PromptIDs))
	copy(usedIDs, st.PromptIDs)

	return &game.MatchResult{
		Players:         results,
		HasWinCondition: true,
		UsedIDs:         usedIDs,
	}, true
}

func (p *Plugin) MergeExtraStats(existing json.RawMessage, playerStats json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(existing)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage("{}"), nil
	}
	return existing, nil
}

func (p *Plugin) MarshalState(state game.State) ([]byte, error) {
	return marshalMatchState(state)
}

func (p *Plugin) UnmarshalState(data []byte) (game.State, error) {
	return unmarshalMatchState(data)
}
