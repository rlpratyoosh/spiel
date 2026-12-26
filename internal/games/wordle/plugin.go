package wordle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/bits"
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
	ActionGuess      = "guess"
	EventInvalidWord = "invalid_word"
	EventGuessResult = "guess_result"
	EventMatchEnd    = "match_end"
)

type Plugin struct {
	ds *dataset.WordleData
}

var _ game.Plugin = (*Plugin)(nil)

func New(ds *dataset.WordleData) *Plugin {
	return &Plugin{ds: ds}
}

func (p *Plugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:                "wordle",
		Name:                "Wordle",
		Tagline:             "Crack the 5-letter word in six guesses.",
		MinPlayers:          2,
		MaxPlayers:          12,
		SupportsSolo:        true,
		SupportsDaily:       true,
		SoloHasWinCondition: true,
		ThemeSlug:           "wordle",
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
	if p.ds == nil || len(p.ds.Answers) == 0 {
		return game.Transition{}, fmt.Errorf("wordle dataset is empty")
	}

	cfg := defaultConfig()
	if ctx.Mode == game.ModeMultiplayer {
		parsed, _, err := parseAndValidateConfig(ctx.Config)
		if err != nil {
			return game.Transition{}, err
		}
		cfg = parsed
	} else {
		cfg.RoundSeconds = 0
	}

	seed1 := uint64(ctx.Seed)
	seed2 := uint64(ctx.Seed) ^ 0x9e3779b97f4a7c15
	pcg := rand.NewPCG(seed1, seed2)
	rng := rand.New(pcg)

	targetWord := p.pickTargetWord(ctx.Mode, ctx.SeenIDs, rng)
	rngState1 := rng.Uint64()
	rngState2 := rng.Uint64()

	var endsAt *time.Time
	if ctx.Mode == game.ModeMultiplayer && cfg.RoundSeconds > 0 {
		t := ctx.Now.Add(time.Duration(cfg.RoundSeconds) * time.Second)
		endsAt = &t
	}

	players := make([]PlayerState, len(ctx.Players))
	for i, pl := range ctx.Players {
		players[i] = PlayerState{
			UserID:      pl.UserID,
			DisplayName: pl.DisplayName,
			AvatarColor: pl.AvatarColor,
			Guesses:     make([]GuessRecord, 0, MaxGuesses),
		}
	}

	st := &MatchState{
		MatchID:      ctx.MatchID,
		Mode:         ctx.Mode,
		RoundSeconds: cfg.RoundSeconds,
		TargetWord:   targetWord,
		StartedAt:    ctx.Now,
		EndsAt:       endsAt,
		Finished:     false,
		Players:      players,
		RNGState1:    rngState1,
		RNGState2:    rngState2,
	}

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
	}, nil
}

func (p *Plugin) pickTargetWord(mode game.Mode, seenIDs []string, rng *rand.Rand) string {
	answers := p.ds.Answers
	if mode == game.ModeDaily {
		idx := rng.IntN(len(answers))
		return answers[idx]
	}

	if mode == game.ModeSolo && len(seenIDs) > 0 {
		seen := make(map[string]struct{}, len(seenIDs))
		for _, id := range seenIDs {
			seen[strings.ToLower(strings.TrimSpace(id))] = struct{}{}
		}
		available := make([]string, 0, len(answers))
		for _, w := range answers {
			if _, ok := seen[w]; !ok {
				available = append(available, w)
			}
		}
		if len(available) > 0 {
			return available[rng.IntN(len(available))]
		}
	}

	return answers[rng.IntN(len(answers))]
}

type guessPayload struct {
	Word string `json:"word"`
}

type invalidWordEvent struct {
	Reason string `json:"reason"`
	Word   string `json:"word,omitempty"`
}

type guessResultEvent struct {
	UserID      uuid.UUID    `json:"user_id"`
	Row         int          `json:"row"`
	Tiles       [5]TileState `json:"tiles"`
	Solved      bool         `json:"solved"`
	Failed      bool         `json:"failed"`
	GuessesUsed int          `json:"guesses_used"`
}

func isValidASCIIFiveLetter(s string) bool {
	if len(s) != 5 {
		return false
	}
	for i := 0; i < 5; i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return true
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

	if st.EndsAt != nil && !now.Before(*st.EndsAt) {
		return p.finishMatch(st), nil
	}

	if action.Type != ActionGuess {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, apperr.New(apperr.CodeInvalidRequest, "unsupported wordle action")
	}

	pl := st.findPlayer(playerID)
	if pl == nil || pl.Forfeited || pl.Finished {
		return game.Transition{State: st, NextTickAt: st.nextTickAt()}, nil
	}

	var payload guessPayload
	if err := json.Unmarshal(action.Payload, &payload); err != nil {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "invalid_format"})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	word := strings.ToLower(strings.TrimSpace(payload.Word))
	echoWord := word
	if len(echoWord) > 32 {
		echoWord = echoWord[:32]
	}
	if !isValidASCIIFiveLetter(word) {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "must_be_5_letters", Word: echoWord})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	if p.ds == nil {
		return game.Transition{}, fmt.Errorf("wordle dataset is nil")
	}
	if _, ok := p.ds.ValidGuesses[word]; !ok {
		ev := privateEvent(playerID, EventInvalidWord, invalidWordEvent{Reason: "not_in_dictionary", Word: echoWord})
		return game.Transition{State: st, NextTickAt: st.nextTickAt(), Events: []game.RoomEvent{ev}}, nil
	}

	tiles := EvaluateGuess(st.TargetWord, word)
	rowIdx := len(pl.Guesses)
	pl.Guesses = append(pl.Guesses, GuessRecord{
		Word:  word,
		Tiles: tiles,
	})

	for i := 0; i < 5; i++ {
		bit := uint8(1 << uint(i))
		if tiles[i] == TileCorrect {
			pl.GreenMask |= bit
			pl.GreenYellowMask |= bit
		} else if tiles[i] == TilePresent {
			pl.GreenYellowMask |= bit
		}
	}

	if word == st.TargetWord {
		pl.Solved = true
		pl.Finished = true
		dur := now.Sub(st.StartedAt).Milliseconds()
		if dur < 0 {
			dur = 0
		}
		pl.SolveDurationMs = dur
	} else if len(pl.Guesses) >= MaxGuesses {
		pl.Failed = true
		pl.Finished = true
	}

	evPayload, _ := json.Marshal(guessResultEvent{
		UserID:      pl.UserID,
		Row:         rowIdx,
		Tiles:       tiles,
		Solved:      pl.Solved,
		Failed:      pl.Failed,
		GuessesUsed: len(pl.Guesses),
	})
	events := []game.RoomEvent{{
		Type:    EventGuessResult,
		Payload: evPayload,
	}}

	if st.allActivePlayersFinished() {
		tr := p.finishMatch(st)
		tr.Events = append(events, tr.Events...)
		return tr, nil
	}

	return game.Transition{
		State:      st,
		NextTickAt: st.nextTickAt(),
		Events:     events,
	}, nil
}

func (p *Plugin) finishMatch(st *MatchState) game.Transition {
	st.Finished = true
	st.EndsAt = nil
	for i := range st.Players {
		if !st.Players[i].Finished {
			st.Players[i].Finished = true
			if !st.Players[i].Solved {
				st.Players[i].Failed = true
			}
		}
	}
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
	if st.EndsAt != nil && !now.Before(*st.EndsAt) {
		return p.finishMatch(st), nil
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
	if pl := st.findPlayer(playerID); pl != nil && !pl.Forfeited {
		pl.Forfeited = true
		if !pl.Finished {
			pl.Finished = true
			if !pl.Solved {
				pl.Failed = true
			}
		}
	}
	if st.allActivePlayersFinished() {
		return p.finishMatch(st), nil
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

type playerRankingKey struct {
	player      PlayerState
	score       int
	greenCount  int
	gyCount     int
	durationMs  int64
	guessesUsed int
}

type playerStatsJSON struct {
	Solved          bool  `json:"solved"`
	GuessesUsed     int   `json:"guesses_used"`
	SolveDurationMs int64 `json:"solve_duration_ms,omitempty"`
}

func (p *Plugin) MatchResult(state game.State) (*game.MatchResult, bool) {
	st, err := asMatchState(state)
	if err != nil || !st.Finished {
		return nil, false
	}

	keys := make([]playerRankingKey, len(st.Players))
	for i, pl := range st.Players {
		guessesUsed := len(pl.Guesses)
		score := 0
		if pl.Solved {
			score = (7 - guessesUsed) * 100
		}
		keys[i] = playerRankingKey{
			player:      pl,
			score:       score,
			greenCount:  bits.OnesCount8(pl.GreenMask),
			gyCount:     bits.OnesCount8(pl.GreenYellowMask),
			durationMs:  pl.SolveDurationMs,
			guessesUsed: guessesUsed,
		}
	}

	sort.SliceStable(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if (a.score > 0) != (b.score > 0) {
			return a.score > 0
		}
		if a.score != b.score {
			return a.score > b.score
		}
		if a.score > 0 && a.durationMs != b.durationMs {
			return a.durationMs < b.durationMs
		}
		if a.greenCount != b.greenCount {
			return a.greenCount > b.greenCount
		}
		if a.gyCount != b.gyCount {
			return a.gyCount > b.gyCount
		}
		return a.player.UserID.String() < b.player.UserID.String()
	})

	isTied := func(a, b playerRankingKey) bool {
		if (a.score > 0) != (b.score > 0) {
			return false
		}
		if a.score != b.score {
			return false
		}
		if a.score > 0 && a.durationMs != b.durationMs {
			return false
		}
		return a.greenCount == b.greenCount && a.gyCount == b.gyCount
	}

	results := make([]game.PlayerResult, len(keys))
	for i, k := range keys {
		rank := i + 1
		if i > 0 && isTied(keys[i-1], k) {
			rank = results[i-1].Rank
		}
		statsRaw, _ := json.Marshal(playerStatsJSON{
			Solved:          k.player.Solved,
			GuessesUsed:     k.guessesUsed,
			SolveDurationMs: k.durationMs,
		})
		results[i] = game.PlayerResult{
			UserID: k.player.UserID,
			Rank:   rank,
			Score:  k.score,
			Won:    rank == 1 && k.score > 0,
			Stats:  statsRaw,
		}
	}

	return &game.MatchResult{
		Players:         results,
		HasWinCondition: true,
		UsedIDs:         []string{st.TargetWord},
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
