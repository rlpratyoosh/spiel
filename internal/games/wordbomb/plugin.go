package wordbomb

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/dataset"
	"spiel/internal/game"
)

const (
	ActionSubmitWord = "submit_word"
	ActionTyping     = "typing"

	EventInvalidWord  = "invalid_word"
	EventWordAccepted = "word_accepted"
	EventTypingUpdate = "typing_update"
	EventBombExploded = "bomb_exploded"
	EventTurnAdvance  = "turn_advance"
	EventMatchEnd     = "match_end"

	typingThrottleInterval = 100 * time.Millisecond
)

type Plugin struct {
	ds         *dataset.WordBombData
	index      *FragmentIndex
	typingMu   sync.Mutex
	lastTyping map[uuid.UUID]time.Time
}

var _ game.Plugin = (*Plugin)(nil)

func New(ds *dataset.WordBombData) *Plugin {
	return &Plugin{
		ds:         ds,
		index:      BuildFragmentIndex(ds),
		lastTyping: make(map[uuid.UUID]time.Time),
	}
}

func (p *Plugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:                "wordbomb",
		Name:                "Word Bomb",
		Tagline:             "Type a valid unused word containing the fragment before the fuse runs out.",
		MinPlayers:          2,
		MaxPlayers:          8,
		SupportsSolo:        true,
		SupportsDaily:       false,
		SoloHasWinCondition: false,
		ThemeSlug:           "wordbomb",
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
	if p.ds == nil || len(p.ds.Words) == 0 || len(p.ds.WordSet) == 0 {
		return game.Transition{}, fmt.Errorf("wordbomb dataset is empty")
	}

	cfg := defaultConfig()
	parsed, _, err := parseAndValidateConfig(ctx.Config)
	if err != nil {
		return game.Transition{}, err
	}
	cfg = parsed

	if ctx.Mode == game.ModeSolo {
		cfg.StartingLives = DefaultStartingLives
	}

	seed1 := uint64(ctx.Seed)
	seed2 := uint64(ctx.Seed) ^ 0x9e3779b97f4a7c15
	pcg := rand.NewPCG(seed1, seed2)
	rng := rand.New(pcg)

	perm := rng.Perm(len(ctx.Players))
	turnOrder := make([]uuid.UUID, len(ctx.Players))
	for i, idx := range perm {
		turnOrder[i] = ctx.Players[idx].UserID
	}

	players := make([]PlayerState, len(ctx.Players))
	for i, pl := range ctx.Players {
		players[i] = PlayerState{
			UserID:      pl.UserID,
			DisplayName: pl.DisplayName,
			AvatarColor: pl.AvatarColor,
			Lives:       cfg.StartingLives,
		}
	}

	minCandidates := minCandidatesForDifficulty(cfg.Difficulty)
	usedSet := make(map[string]struct{})
	fragment, ok := p.index.PickFragment(rng, usedSet, minCandidates)
	rngState1 := rng.Uint64()
	rngState2 := rng.Uint64()

	st := &MatchState{
		MatchID:       ctx.MatchID,
		Mode:          ctx.Mode,
		StartingLives: cfg.StartingLives,
		InitialFuseMs: cfg.InitialFuseMs,
		Difficulty:    cfg.Difficulty,
		MinCandidates: minCandidates,
		AlphabetMode:  cfg.AlphabetMode,
		TurnOrder:     turnOrder,
		ActivePos:     0,
		TurnIndex:     0,
		UsedWords:     make(map[string]bool),
		Players:       players,
		RNGState1:     rngState1,
		RNGState2:     rngState2,
	}

	if !ok || len(players) == 0 {
		if !ok && len(players) > 0 {
			st.Exhausted = true
		}
		return p.finishMatch(st), nil
	}

	fuseMs := fuseDurationMs(cfg.InitialFuseMs, 0)
	endsAt := ctx.Now.Add(time.Duration(fuseMs) * time.Millisecond)
	st.CurrentFragment = fragment
	st.FuseMs = fuseMs
	st.TurnStartedAt = ctx.Now
	st.TurnEndsAt = &endsAt

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
	}, nil
}

type submitWordPayload struct {
	Word string `json:"word"`
}

type typingPayload struct {
	Draft string `json:"draft"`
}

type invalidWordEvent struct {
	Reason string `json:"reason"`
	Word   string `json:"word,omitempty"`
}

type wordAcceptedEvent struct {
	UserID       uuid.UUID `json:"user_id"`
	Word         string    `json:"word"`
	Lives        int       `json:"lives"`
	BonusEarned  bool      `json:"bonus_earned"`
	CurrentStrk  int       `json:"current_streak"`
	AcceptedCnt  int       `json:"accepted_words"`
}

type typingUpdateEvent struct {
	UserID uuid.UUID `json:"user_id"`
	Draft  string    `json:"draft"`
}

type bombExplodedEvent struct {
	UserID     uuid.UUID `json:"user_id"`
	Lives      int       `json:"lives"`
	Eliminated bool      `json:"eliminated"`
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

func publicEvent(eventType string, payload any) game.RoomEvent {
	raw, _ := json.Marshal(payload)
	return game.RoomEvent{
		Type:    eventType,
		Payload: raw,
	}
}

func sanitizeASCIIDraft(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s) && b.Len() < MaxTypingDraftLen; i++ {
		c := s[i]
		if c >= 0x20 && c <= 0x7e {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (p *Plugin) HandleAction(state game.State, playerID uuid.UUID, action game.Action, now time.Time) (game.Transition, error) {
	st, err := asMatchState(state)
	if err != nil {
		return game.Transition{}, err
	}
	if st.Finished {
		return game.Transition{State: st, NextTickAt: nil, Finished: true}, nil
	}

	if st.TurnEndsAt != nil && !now.Before(*st.TurnEndsAt) {
		return p.handleTimeout(st, now), nil
	}

	switch action.Type {
	case ActionSubmitWord:
		return p.handleSubmitWord(st, playerID, action.Payload, now)
	case ActionTyping:
		return p.handleTyping(st, playerID, action.Payload, now)
	default:
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, apperr.New(apperr.CodeInvalidRequest, "unsupported wordbomb action")
	}
}

func (p *Plugin) handleTyping(st *MatchState, playerID uuid.UUID, rawPayload json.RawMessage, now time.Time) (game.Transition, error) {
	ap := st.activePlayer()
	if ap == nil || ap.UserID != playerID || ap.Eliminated || ap.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), SkipCheckpoint: true}, nil
	}

	p.typingMu.Lock()
	if p.lastTyping == nil {
		p.lastTyping = make(map[uuid.UUID]time.Time)
	}
	if prev, ok := p.lastTyping[st.MatchID]; ok && now.Sub(prev) < typingThrottleInterval {
		p.typingMu.Unlock()
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), SkipCheckpoint: true}, nil
	}
	p.lastTyping[st.MatchID] = now
	p.typingMu.Unlock()

	var payload typingPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), SkipCheckpoint: true}, nil
	}

	// Do not mutate durable MatchState for ephemeral SkipCheckpoint typing updates.
	draft := sanitizeASCIIDraft(payload.Draft)
	ev := publicEvent(EventTypingUpdate, typingUpdateEvent{
		UserID: ap.UserID,
		Draft:  draft,
	})
	return game.Transition{
		State:          st,
		NextTickAt:     st.nextTickAt(),
		Events:         []game.RoomEvent{ev},
		SkipCheckpoint: true,
	}, nil
}

func (p *Plugin) handleSubmitWord(st *MatchState, playerID uuid.UUID, rawPayload json.RawMessage, now time.Time) (game.Transition, error) {
	ap := st.activePlayer()
	if ap == nil || ap.UserID != playerID || ap.Eliminated || ap.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	var payload submitWordPayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "invalid_format"})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	word := strings.ToLower(strings.TrimSpace(payload.Word))
	echoWord := word
	if len(echoWord) > 64 {
		echoWord = echoWord[:64]
	}
	if len(word) < 2 {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "too_short", Word: echoWord})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}
	if !strings.Contains(word, st.CurrentFragment) {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "missing_fragment", Word: echoWord})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}
	if st.UsedWords[word] {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "already_used", Word: echoWord})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}
	if p.ds == nil {
		return game.Transition{}, fmt.Errorf("wordbomb dataset is nil")
	}
	if _, ok := p.ds.WordSet[word]; !ok {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "not_in_dictionary", Word: echoWord})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	st.UsedWords[word] = true
	ap.AcceptedWords++
	ap.CurrentStreak++
	if ap.CurrentStreak > ap.BestWordStreak {
		ap.BestWordStreak = ap.CurrentStreak
	}
	ap.TypingDraft = ""

	targetMask := checklistTargetMask(st.AlphabetMode)
	for i := 0; i < len(word); i++ {
		c := word[i]
		if c >= 'a' && c <= 'z' {
			bit := uint32(1) << uint(c-'a')
			if targetMask&bit != 0 {
				ap.ChecklistMask |= bit
			}
		}
	}

	bonusEarned := false
	if (ap.ChecklistMask & targetMask) == targetMask {
		bonusEarned = true
		ap.ChecklistMask = 0
		if ap.Lives < MaxLives {
			ap.Lives++
		}
	}

	acceptedEv := publicEvent(EventWordAccepted, wordAcceptedEvent{
		UserID:      ap.UserID,
		Word:        word,
		Lives:       ap.Lives,
		BonusEarned: bonusEarned,
		CurrentStrk: ap.CurrentStreak,
		AcceptedCnt: ap.AcceptedWords,
	})

	st.TurnIndex++
	tr := p.advanceTurn(st, now)
	tr.Events = append([]game.RoomEvent{acceptedEv}, tr.Events...)
	return tr, nil
}

func (p *Plugin) handleTimeout(st *MatchState, now time.Time) game.Transition {
	ap := st.activePlayer()
	var events []game.RoomEvent
	if ap != nil && !ap.Eliminated && !ap.Forfeited {
		ap.Lives--
		ap.CurrentStreak = 0
		ap.TypingDraft = ""
		if ap.Lives <= 0 {
			ap.Lives = 0
			ap.Eliminated = true
			ap.EliminatedAtTurn = st.TurnIndex
		}
		events = append(events, publicEvent(EventBombExploded, bombExplodedEvent{
			UserID:     ap.UserID,
			Lives:      ap.Lives,
			Eliminated: ap.Eliminated,
		}))
	}

	st.TurnIndex++
	if p.shouldFinish(st) {
		tr := p.finishMatch(st)
		tr.Events = append(events, tr.Events...)
		return tr
	}

	tr := p.advanceTurn(st, now)
	tr.Events = append(events, tr.Events...)
	return tr
}

func (p *Plugin) shouldFinish(st *MatchState) bool {
	alive := st.alivePlayersCount()
	if st.Mode == game.ModeSolo {
		return alive == 0
	}
	return alive <= 1
}

func (p *Plugin) advanceTurn(st *MatchState, now time.Time) game.Transition {
	if p.shouldFinish(st) {
		return p.finishMatch(st)
	}

	n := len(st.TurnOrder)
	if n == 0 {
		return p.finishMatch(st)
	}

	nextPos := st.ActivePos
	for step := 1; step <= n; step++ {
		cand := (st.ActivePos + step) % n
		if pl := st.findPlayer(st.TurnOrder[cand]); pl != nil && !pl.Eliminated && !pl.Forfeited {
			nextPos = cand
			break
		}
	}
	st.ActivePos = nextPos

	pcg := rand.NewPCG(st.RNGState1, st.RNGState2)
	rng := rand.New(pcg)
	fragment, ok := p.index.PickFragment(rng, st.usedSet(), st.MinCandidates)
	st.RNGState1 = rng.Uint64()
	st.RNGState2 = rng.Uint64()

	if !ok {
		st.Exhausted = true
		return p.finishMatch(st)
	}

	fuseMs := fuseDurationMs(st.InitialFuseMs, st.TurnIndex)
	endsAt := now.Add(time.Duration(fuseMs) * time.Millisecond)
	st.CurrentFragment = fragment
	st.FuseMs = fuseMs
	st.TurnStartedAt = now
	st.TurnEndsAt = &endsAt

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     []game.RoomEvent{{Type: EventTurnAdvance}},
	}
}

func (p *Plugin) finishMatch(st *MatchState) game.Transition {
	p.typingMu.Lock()
	delete(p.lastTyping, st.MatchID)
	p.typingMu.Unlock()
	st.Finished = true
	st.TurnEndsAt = nil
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
	if st.TurnEndsAt != nil && !now.Before(*st.TurnEndsAt) {
		return p.handleTimeout(st, now), nil
	}
	return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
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

	pl := st.findPlayer(playerID)
	if pl == nil || pl.Forfeited {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	wasActive := false
	if ap := st.activePlayer(); ap != nil && ap.UserID == playerID {
		wasActive = true
	}

	pl.Forfeited = true
	pl.Eliminated = true
	pl.EliminatedAtTurn = st.TurnIndex
	pl.Lives = 0
	pl.TypingDraft = ""

	if p.shouldFinish(st) {
		return p.finishMatch(st), nil
	}
	if wasActive {
		st.TurnIndex++
		return p.advanceTurn(st, now), nil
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
	AcceptedWords  int `json:"accepted_words"`
	BestWordStreak int `json:"best_word_streak"`
	LivesRemaining int `json:"lives_remaining"`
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
				AcceptedWords:  pl.AcceptedWords,
				BestWordStreak: pl.BestWordStreak,
				LivesRemaining: pl.Lives,
			})
			results[i] = game.PlayerResult{
				UserID: pl.UserID,
				Rank:   1,
				Score:  pl.AcceptedWords,
				Won:    false,
				Stats:  statsRaw,
			}
		}
		return &game.MatchResult{
			Players:         results,
			HasWinCondition: false,
		}, true
	}

	sort.SliceStable(players, func(i, j int) bool {
		a, b := players[i], players[j]
		if a.Eliminated != b.Eliminated {
			return !a.Eliminated
		}
		if a.Eliminated && a.EliminatedAtTurn != b.EliminatedAtTurn {
			return a.EliminatedAtTurn > b.EliminatedAtTurn
		}
		if a.Lives != b.Lives {
			return a.Lives > b.Lives
		}
		if a.AcceptedWords != b.AcceptedWords {
			return a.AcceptedWords > b.AcceptedWords
		}
		return a.UserID.String() < b.UserID.String()
	})

	isTied := func(a, b PlayerState) bool {
		if a.Eliminated != b.Eliminated {
			return false
		}
		if st.Exhausted && !a.Eliminated && !b.Eliminated {
			return true
		}
		if a.Eliminated && a.EliminatedAtTurn != b.EliminatedAtTurn {
			return false
		}
		return a.Lives == b.Lives && a.AcceptedWords == b.AcceptedWords
	}

	results := make([]game.PlayerResult, len(players))
	for i, pl := range players {
		rank := i + 1
		if i > 0 && isTied(players[i-1], pl) {
			rank = results[i-1].Rank
		}
		statsRaw, _ := json.Marshal(playerStatsJSON{
			AcceptedWords:  pl.AcceptedWords,
			BestWordStreak: pl.BestWordStreak,
			LivesRemaining: pl.Lives,
		})
		results[i] = game.PlayerResult{
			UserID: pl.UserID,
			Rank:   rank,
			Score:  pl.AcceptedWords,
			Won:    rank == 1,
			Stats:  statsRaw,
		}
	}

	return &game.MatchResult{
		Players:         results,
		HasWinCondition: true,
	}, true
}

func (p *Plugin) MergeExtraStats(existing json.RawMessage, playerStats json.RawMessage) (json.RawMessage, error) {
	extra := make(map[string]any)
	trimmedExisting := bytes.TrimSpace(existing)
	if len(trimmedExisting) > 0 && !bytes.Equal(trimmedExisting, []byte("null")) {
		if err := json.Unmarshal(trimmedExisting, &extra); err != nil {
			return nil, fmt.Errorf("unmarshal existing extra stats: %w", err)
		}
	}

	var incoming struct {
		BestWordStreak int `json:"best_word_streak"`
	}
	trimmedStats := bytes.TrimSpace(playerStats)
	if len(trimmedStats) > 0 && !bytes.Equal(trimmedStats, []byte("null")) {
		if err := json.Unmarshal(trimmedStats, &incoming); err != nil {
			return nil, fmt.Errorf("unmarshal incoming wordbomb stats: %w", err)
		}
	}

	currentBest := 0
	if raw, ok := extra["best_word_streak"]; ok {
		if f, ok := raw.(float64); ok {
			currentBest = int(f)
		}
	}
	if incoming.BestWordStreak > currentBest {
		extra["best_word_streak"] = incoming.BestWordStreak
	} else {
		extra["best_word_streak"] = currentBest
	}

	return json.Marshal(extra)
}

func (p *Plugin) MarshalState(state game.State) ([]byte, error) {
	return marshalMatchState(state)
}

func (p *Plugin) UnmarshalState(data []byte) (game.State, error) {
	return unmarshalMatchState(data)
}
