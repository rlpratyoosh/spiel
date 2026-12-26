package higherlower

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
	ActionPick      = "pick"
	ActionNextRound = "next_round"

	ChoiceHigher = "higher"
	ChoiceLower  = "lower"

	EventPlayerLocked = "player_locked"
	EventRoundReveal  = "round_reveal"
	EventRoundAdvance = "round_advance"
	EventMatchEnd     = "match_end"
)

type Plugin struct {
	ds *dataset.HigherLowerData
}

var _ game.Plugin = (*Plugin)(nil)

func New(ds *dataset.HigherLowerData) *Plugin {
	return &Plugin{ds: ds}
}

func (p *Plugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:                "higherlower",
		Name:                "Higher / Lower",
		Tagline:             "Compare two items and call higher or lower before time runs out.",
		MinPlayers:          2,
		MaxPlayers:          12,
		SupportsSolo:        true,
		SupportsDaily:       false,
		SoloHasWinCondition: false,
		ThemeSlug:           "higherlower",
	}
}

func (p *Plugin) ConfigSchema() []game.ConfigField {
	return configSchema(p.ds)
}

func (p *Plugin) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	_, normalized, err := parseAndValidateConfig(raw, p.ds)
	return normalized, err
}

func (p *Plugin) NewMatch(ctx game.MatchInitContext) (game.Transition, error) {
	if p.ds == nil || len(p.ds.Decks) == 0 {
		return game.Transition{}, fmt.Errorf("higherlower dataset is empty")
	}

	cfg, _, err := parseAndValidateConfig(ctx.Config, p.ds)
	if err != nil {
		return game.Transition{}, err
	}

	seed1 := uint64(ctx.Seed)
	seed2 := uint64(ctx.Seed) ^ 0x9e3779b97f4a7c15
	pcg := rand.NewPCG(seed1, seed2)
	rng := rand.New(pcg)

	usedByDeck := make(map[string][]string)
	pair, err := p.drawPair(rng, cfg.Deck, usedByDeck, nil)
	if err != nil {
		return game.Transition{}, err
	}
	rngState1 := rng.Uint64()
	rngState2 := rng.Uint64()

	totalRounds := 0
	var phaseEndsAt *time.Time
	if ctx.Mode == game.ModeMultiplayer {
		if cfg.Variant == VariantShowdown {
			totalRounds = ShowdownRounds
		}
		endsAt := ctx.Now.Add(time.Duration(cfg.RoundMs) * time.Millisecond)
		phaseEndsAt = &endsAt
	}

	players := make([]PlayerState, len(ctx.Players))
	for i, pl := range ctx.Players {
		players[i] = PlayerState{
			UserID:      pl.UserID,
			DisplayName: pl.DisplayName,
			AvatarColor: pl.AvatarColor,
		}
	}

	st := &MatchState{
		MatchID:        ctx.MatchID,
		Mode:           ctx.Mode,
		Variant:        cfg.Variant,
		DeckFilter:     cfg.Deck,
		RoundMs:        cfg.RoundMs,
		TotalRounds:    totalRounds,
		RoundNumber:    1,
		Phase:          PhasePlaying,
		RoundStartedAt: ctx.Now,
		PhaseEndsAt:    phaseEndsAt,
		CurrentPair:    pair,
		UsedByDeck:     usedByDeck,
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

func (p *Plugin) selectDeck(rng *rand.Rand, deckFilter string) (dataset.Deck, error) {
	if p.ds == nil || len(p.ds.Decks) == 0 {
		return dataset.Deck{}, fmt.Errorf("higherlower dataset is empty")
	}
	if deckFilter == "" || deckFilter == DeckMixed {
		return p.ds.Decks[rng.IntN(len(p.ds.Decks))], nil
	}
	deck, ok := p.ds.DecksByID[deckFilter]
	if !ok {
		return dataset.Deck{}, fmt.Errorf("unknown higherlower deck %q", deckFilter)
	}
	return deck, nil
}

func drawItemFromDeck(rng *rand.Rand, deck dataset.Deck, usedByDeck map[string][]string, excludeIDs ...string) (dataset.DeckItem, error) {
	if len(deck.Items) == 0 {
		return dataset.DeckItem{}, fmt.Errorf("deck %q has no items", deck.DeckID)
	}

	excluded := make(map[string]struct{}, len(excludeIDs))
	for _, id := range excludeIDs {
		if id != "" {
			excluded[id] = struct{}{}
		}
	}

	usedList := usedByDeck[deck.DeckID]
	usedSet := make(map[string]struct{}, len(usedList))
	for _, id := range usedList {
		usedSet[id] = struct{}{}
	}

	candidates := make([]dataset.DeckItem, 0, len(deck.Items))
	for _, item := range deck.Items {
		if _, ex := excluded[item.ID]; ex {
			continue
		}
		if _, u := usedSet[item.ID]; u {
			continue
		}
		candidates = append(candidates, item)
	}

	if len(candidates) == 0 {
		// Deck exhaustion fallback: reshuffle by clearing used list while still
		// excluding immediately preceding item(s) to avoid back-to-back repeats.
		usedList = nil
		for _, item := range deck.Items {
			if _, ex := excluded[item.ID]; ex {
				continue
			}
			candidates = append(candidates, item)
		}
	}
	if len(candidates) == 0 {
		candidates = deck.Items
	}

	picked := candidates[rng.IntN(len(candidates))]
	usedByDeck[deck.DeckID] = append(usedList, picked.ID)
	return picked, nil
}

func (p *Plugin) drawPair(rng *rand.Rand, deckFilter string, usedByDeck map[string][]string, chainFrom *RoundPair, prevExcludeIDs ...string) (RoundPair, error) {
	if chainFrom != nil {
		deck, ok := p.ds.DecksByID[chainFrom.DeckID]
		if !ok {
			return RoundPair{}, fmt.Errorf("unknown higherlower deck %q", chainFrom.DeckID)
		}
		itemA := chainFrom.ItemB
		itemB, err := drawItemFromDeck(rng, deck, usedByDeck, itemA.ID)
		if err != nil {
			return RoundPair{}, err
		}
		return RoundPair{
			DeckID:      deck.DeckID,
			DeckTitle:   deck.Title,
			MetricLabel: deck.MetricLabel,
			Unit:        deck.Unit,
			ItemA:       itemA,
			ItemB: ItemSnapshot{
				ID:       itemB.ID,
				Name:     itemB.Name,
				Subtitle: itemB.Subtitle,
				Value:    itemB.Value,
			},
		}, nil
	}

	deck, err := p.selectDeck(rng, deckFilter)
	if err != nil {
		return RoundPair{}, err
	}
	itemA, err := drawItemFromDeck(rng, deck, usedByDeck, prevExcludeIDs...)
	if err != nil {
		return RoundPair{}, err
	}
	itemB, err := drawItemFromDeck(rng, deck, usedByDeck, itemA.ID)
	if err != nil {
		return RoundPair{}, err
	}

	return RoundPair{
		DeckID:      deck.DeckID,
		DeckTitle:   deck.Title,
		MetricLabel: deck.MetricLabel,
		Unit:        deck.Unit,
		ItemA: ItemSnapshot{
			ID:       itemA.ID,
			Name:     itemA.Name,
			Subtitle: itemA.Subtitle,
			Value:    itemA.Value,
		},
		ItemB: ItemSnapshot{
			ID:       itemB.ID,
			Name:     itemB.Name,
			Subtitle: itemB.Subtitle,
			Value:    itemB.Value,
		},
	}, nil
}

type pickPayload struct {
	Choice string `json:"choice"`
}

type playerLockedEvent struct {
	UserID uuid.UUID `json:"user_id"`
}

func publicEvent(eventType string, payload any) game.RoomEvent {
	raw, _ := json.Marshal(payload)
	return game.RoomEvent{
		Type:    eventType,
		Payload: raw,
	}
}

func evaluateChoice(choice string, valA float64, valB float64) bool {
	if choice == ChoiceHigher {
		return valB >= valA
	}
	if choice == ChoiceLower {
		return valB <= valA
	}
	return false
}

func speedBonusFor(roundMs int, elapsedMs int64) int {
	if roundMs <= 0 {
		return 0
	}
	remaining := int64(roundMs) - elapsedMs
	if remaining <= 0 {
		return 0
	}
	return int((50 * remaining) / int64(roundMs))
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
	case ActionPick:
		return p.handlePick(st, playerID, action.Payload, now)
	case ActionNextRound:
		return p.handleNextRound(st, playerID, now)
	default:
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, apperr.New(apperr.CodeInvalidRequest, "unsupported higherlower action")
	}
}

func (p *Plugin) handlePick(st *MatchState, playerID uuid.UUID, rawPayload json.RawMessage, now time.Time) (game.Transition, error) {
	if st.Phase != PhasePlaying {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	pl := st.findPlayer(playerID)
	if pl == nil || pl.Eliminated || pl.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	if pl.RoundPick != nil && pl.RoundPick.Locked {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	var payload pickPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, apperr.New(apperr.CodeInvalidRequest, "invalid pick payload")
	}
	choice := strings.ToLower(strings.TrimSpace(payload.Choice))
	if choice != ChoiceHigher && choice != ChoiceLower {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, apperr.New(apperr.CodeInvalidRequest, "choice must be higher or lower")
	}

	elapsedMs := now.Sub(st.RoundStartedAt).Milliseconds()
	if elapsedMs < 0 {
		elapsedMs = 0
	}

	if st.Mode == game.ModeMultiplayer && elapsedMs > int64(st.RoundMs) {
		pl.RoundPick = &PlayerPick{
			Choice:     choice,
			ElapsedMs:  elapsedMs,
			Correct:    false,
			Points:     0,
			SpeedBonus: 0,
			Locked:     true,
			TimedOut:   true,
		}
		return p.enterReveal(st, now), nil
	}

	correct := evaluateChoice(choice, st.CurrentPair.ItemA.Value, st.CurrentPair.ItemB.Value)
	bonus := 0
	points := 0
	if correct {
		if st.Mode == game.ModeMultiplayer {
			bonus = speedBonusFor(st.RoundMs, elapsedMs)
			points = 100 + bonus
		} else {
			points = 1
		}
	}

	pl.RoundPick = &PlayerPick{
		Choice:     choice,
		ElapsedMs:  elapsedMs,
		Correct:    correct,
		Points:     points,
		SpeedBonus: bonus,
		Locked:     true,
		TimedOut:   false,
	}

	lockEv := publicEvent(EventPlayerLocked, playerLockedEvent{UserID: pl.UserID})
	if st.allActivePlayersLocked() {
		tr := p.enterReveal(st, now)
		tr.Events = append([]game.RoomEvent{lockEv}, tr.Events...)
		return tr, nil
	}

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     []game.RoomEvent{lockEv},
	}, nil
}

func (p *Plugin) handleNextRound(st *MatchState, playerID uuid.UUID, now time.Time) (game.Transition, error) {
	if st.Mode != game.ModeSolo {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	if st.Phase != PhaseReveal {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	pl := st.findPlayer(playerID)
	if pl == nil || pl.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}
	return p.advanceAfterReveal(st, now)
}

func (p *Plugin) enterReveal(st *MatchState, now time.Time) game.Transition {
	activeCorrect := 0
	activeCount := 0
	for i := range st.Players {
		pl := &st.Players[i]
		if pl.Eliminated || pl.Forfeited {
			continue
		}
		activeCount++
		if pl.RoundPick == nil {
			pl.RoundPick = &PlayerPick{
				ElapsedMs:  int64(st.RoundMs),
				Correct:    false,
				Points:     0,
				SpeedBonus: 0,
				Locked:     true,
				TimedOut:   true,
			}
		}
		if pl.RoundPick.Correct {
			activeCorrect++
		}
	}

	for i := range st.Players {
		pl := &st.Players[i]
		if pl.Eliminated || pl.Forfeited || pl.RoundPick == nil {
			continue
		}
		pl.LastCorrect = pl.RoundPick.Correct

		if st.Mode == game.ModeSolo {
			if pl.RoundPick.Correct {
				pl.CurrentChain++
				if pl.CurrentChain > pl.BestChain {
					pl.BestChain = pl.CurrentChain
				}
				pl.CorrectPicks++
				pl.TotalScore = pl.BestChain
			} else {
				pl.CurrentChain = 0
			}
			continue
		}

		if st.Variant == VariantShowdown {
			if pl.RoundPick.Correct {
				pl.TotalScore += pl.RoundPick.Points
				pl.CorrectPicks++
				pl.TotalCorrectElapsedMs += pl.RoundPick.ElapsedMs
				pl.CumulativeSpeedBonus += pl.RoundPick.SpeedBonus
			}
			continue
		}

		// Elimination variant: if everyone misses, all remaining players survive
		// into a sudden-death next round.
		if pl.RoundPick.Correct {
			pl.CorrectPicks++
			pl.CumulativeSpeedBonus += pl.RoundPick.SpeedBonus
			pl.TotalCorrectElapsedMs += pl.RoundPick.ElapsedMs
			pl.TotalScore = pl.CorrectPicks*100 + pl.CumulativeSpeedBonus
		} else if activeCorrect > 0 && activeCount > 0 {
			pl.Eliminated = true
			pl.RoundsSurvived = st.RoundNumber - 1
		}
	}

	st.Phase = PhaseReveal
	revealDur := MultiplayerRevealDuration
	if st.Mode == game.ModeSolo {
		revealDur = SoloRevealDuration
	}
	endsAt := now.Add(revealDur)
	st.PhaseEndsAt = &endsAt

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     []game.RoomEvent{{Type: EventRoundReveal}},
	}
}

func (p *Plugin) advanceAfterReveal(st *MatchState, now time.Time) (game.Transition, error) {
	if st.Mode == game.ModeSolo {
		if len(st.Players) == 0 || st.Players[0].Forfeited || !st.Players[0].LastCorrect {
			return p.finishMatch(st), nil
		}
	} else if st.Variant == VariantShowdown {
		if st.RoundNumber >= st.TotalRounds {
			return p.finishMatch(st), nil
		}
	} else {
		if st.alivePlayersCount() <= 1 {
			for i := range st.Players {
				if !st.Players[i].Eliminated && !st.Players[i].Forfeited {
					st.Players[i].RoundsSurvived = st.RoundNumber
				}
			}
			return p.finishMatch(st), nil
		}
	}

	var chainFrom *RoundPair
	var prevExclude []string
	if st.Mode == game.ModeSolo && st.DeckFilter != DeckMixed {
		prev := st.CurrentPair
		chainFrom = &prev
	} else {
		prevExclude = []string{st.CurrentPair.ItemA.ID, st.CurrentPair.ItemB.ID}
	}

	pcg := rand.NewPCG(st.RNGState1, st.RNGState2)
	rng := rand.New(pcg)
	pair, err := p.drawPair(rng, st.DeckFilter, st.UsedByDeck, chainFrom, prevExclude...)
	if err != nil {
		return game.Transition{}, err
	}
	st.RNGState1 = rng.Uint64()
	st.RNGState2 = rng.Uint64()

	for i := range st.Players {
		st.Players[i].RoundPick = nil
		st.Players[i].LastCorrect = false
	}

	st.RoundNumber++
	st.CurrentPair = pair
	st.Phase = PhasePlaying
	st.RoundStartedAt = now
	if st.Mode == game.ModeMultiplayer {
		endsAt := now.Add(time.Duration(st.RoundMs) * time.Millisecond)
		st.PhaseEndsAt = &endsAt
	} else {
		st.PhaseEndsAt = nil
	}

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     []game.RoomEvent{{Type: EventRoundAdvance}},
	}, nil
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
	case PhasePlaying:
		return p.enterReveal(st, now), nil
	case PhaseReveal:
		return p.advanceAfterReveal(st, now)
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
		if st.Variant == VariantElimination && !pl.Eliminated {
			pl.Eliminated = true
			if st.Phase == PhaseReveal {
				pl.RoundsSurvived = st.RoundNumber
			} else {
				pl.RoundsSurvived = st.RoundNumber - 1
			}
		}
	}

	alive := st.alivePlayersCount()
	if st.Mode == game.ModeSolo && alive == 0 {
		return p.finishMatch(st), nil
	}
	if st.Mode == game.ModeMultiplayer && (alive == 0 || (st.Variant == VariantElimination && alive <= 1)) {
		// Score any locked-in picks from the current playing round before finishing.
		if st.Phase == PhasePlaying {
			tr := p.enterReveal(st, now)
			if tr.Finished {
				return tr, nil
			}
		}
		if st.Variant == VariantElimination {
			for i := range st.Players {
				if !st.Players[i].Eliminated && !st.Players[i].Forfeited {
					st.Players[i].RoundsSurvived = st.RoundNumber
				}
			}
		}
		return p.finishMatch(st), nil
	}

	if st.Phase == PhasePlaying && st.allActivePlayersLocked() {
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
	CorrectPicks          int   `json:"correct_picks"`
	BestChain             int   `json:"best_chain,omitempty"`
	RoundsSurvived        int   `json:"rounds_survived,omitempty"`
	CumulativeSpeedBonus  int   `json:"cumulative_speed_bonus,omitempty"`
	TotalCorrectElapsedMs int64 `json:"total_correct_elapsed_ms,omitempty"`
}

func (p *Plugin) MatchResult(state game.State) (*game.MatchResult, bool) {
	st, err := asMatchState(state)
	if err != nil || !st.Finished {
		return nil, false
	}

	players := make([]PlayerState, len(st.Players))
	copy(players, st.Players)

	if st.Mode == game.ModeSolo {
		results := make([]game.PlayerResult, len(players))
		for i, pl := range players {
			statsRaw, _ := json.Marshal(playerStatsJSON{
				CorrectPicks: pl.CorrectPicks,
				BestChain:    pl.BestChain,
			})
			results[i] = game.PlayerResult{
				UserID: pl.UserID,
				Rank:   1,
				Score:  pl.BestChain,
				Won:    false,
				Stats:  statsRaw,
			}
		}
		return &game.MatchResult{
			Players:         results,
			HasWinCondition: false,
		}, true
	}

	if st.Variant == VariantElimination {
		sort.SliceStable(players, func(i, j int) bool {
			a, b := players[i], players[j]
			if a.RoundsSurvived != b.RoundsSurvived {
				return a.RoundsSurvived > b.RoundsSurvived
			}
			if a.CumulativeSpeedBonus != b.CumulativeSpeedBonus {
				return a.CumulativeSpeedBonus > b.CumulativeSpeedBonus
			}
			return a.UserID.String() < b.UserID.String()
		})

		results := make([]game.PlayerResult, len(players))
		for i, pl := range players {
			rank := i + 1
			if i > 0 &&
				players[i-1].RoundsSurvived == pl.RoundsSurvived &&
				players[i-1].CumulativeSpeedBonus == pl.CumulativeSpeedBonus {
				rank = results[i-1].Rank
			}
			score := pl.CorrectPicks*100 + pl.CumulativeSpeedBonus
			statsRaw, _ := json.Marshal(playerStatsJSON{
				CorrectPicks:         pl.CorrectPicks,
				RoundsSurvived:       pl.RoundsSurvived,
				CumulativeSpeedBonus: pl.CumulativeSpeedBonus,
			})
			results[i] = game.PlayerResult{
				UserID: pl.UserID,
				Rank:   rank,
				Score:  score,
				Won:    rank == 1,
				Stats:  statsRaw,
			}
		}
		return &game.MatchResult{
			Players:         results,
			HasWinCondition: true,
		}, true
	}

	// Showdown ranking: score DESC, correct_picks DESC, total_correct_elapsed_ms ASC.
	sort.SliceStable(players, func(i, j int) bool {
		a, b := players[i], players[j]
		if a.TotalScore != b.TotalScore {
			return a.TotalScore > b.TotalScore
		}
		if a.CorrectPicks != b.CorrectPicks {
			return a.CorrectPicks > b.CorrectPicks
		}
		if a.TotalCorrectElapsedMs != b.TotalCorrectElapsedMs {
			return a.TotalCorrectElapsedMs < b.TotalCorrectElapsedMs
		}
		return a.UserID.String() < b.UserID.String()
	})

	results := make([]game.PlayerResult, len(players))
	for i, pl := range players {
		rank := i + 1
		if i > 0 &&
			players[i-1].TotalScore == pl.TotalScore &&
			players[i-1].CorrectPicks == pl.CorrectPicks &&
			players[i-1].TotalCorrectElapsedMs == pl.TotalCorrectElapsedMs {
			rank = results[i-1].Rank
		}
		statsRaw, _ := json.Marshal(playerStatsJSON{
			CorrectPicks:          pl.CorrectPicks,
			CumulativeSpeedBonus:  pl.CumulativeSpeedBonus,
			TotalCorrectElapsedMs: pl.TotalCorrectElapsedMs,
		})
		results[i] = game.PlayerResult{
			UserID: pl.UserID,
			Rank:   rank,
			Score:  pl.TotalScore,
			Won:    rank == 1 && pl.TotalScore > 0,
			Stats:  statsRaw,
		}
	}

	return &game.MatchResult{
		Players:         results,
		HasWinCondition: true,
	}, true
}

func (p *Plugin) MergeExtraStats(existing json.RawMessage, _ json.RawMessage) (json.RawMessage, error) {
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
