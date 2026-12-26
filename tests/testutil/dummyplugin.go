package testutil

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

type DummyState struct {
	Players      []uuid.UUID `json:"players"`
	Disconnected []uuid.UUID `json:"disconnected,omitempty"`
	Score        int         `json:"score"`
	Finished     bool        `json:"finished"`
	TickAt       *time.Time  `json:"tick_at,omitempty"`
}

type DummyPlugin struct {
	Slug         string
	MinPlayers   int
	MaxPlayers   int
	SupportsSolo bool
	SupportsDly  bool
}

func NewDummyPlugin(slug string) *DummyPlugin {
	return &DummyPlugin{
		Slug:         slug,
		MinPlayers:   1,
		MaxPlayers:   16,
		SupportsSolo: true,
		SupportsDly:  true,
	}
}

func (d *DummyPlugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:          d.Slug,
		Name:          d.Slug,
		MinPlayers:    d.MinPlayers,
		MaxPlayers:    d.MaxPlayers,
		SupportsSolo:  d.SupportsSolo,
		SupportsDaily: d.SupportsDly,
	}
}

func (d *DummyPlugin) ConfigSchema() []game.ConfigField { return nil }

func (d *DummyPlugin) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return json.RawMessage(`{}`), nil
	}
	return raw, nil
}

func (d *DummyPlugin) NewMatch(ctx game.MatchInitContext) (game.Transition, error) {
	ids := make([]uuid.UUID, len(ctx.Players))
	for i, p := range ctx.Players {
		ids[i] = p.UserID
	}
	st := &DummyState{Players: ids}
	return game.Transition{State: st}, nil
}

func (d *DummyPlugin) HandleAction(state game.State, _ uuid.UUID, action game.Action, _ time.Time) (game.Transition, error) {
	st := state.(*DummyState)
	cp := *st
	if action.Type == "score" {
		cp.Score += 10
	}
	if action.Type == "finish" {
		cp.Finished = true
		return game.Transition{State: &cp, Finished: true}, nil
	}
	return game.Transition{State: &cp, NextTickAt: cp.TickAt}, nil
}

func (d *DummyPlugin) OnTick(state game.State, _ time.Time) (game.Transition, error) {
	st := state.(*DummyState)
	cp := *st
	cp.TickAt = nil
	return game.Transition{State: &cp}, nil
}

func (d *DummyPlugin) NextTickAt(state game.State) *time.Time {
	st := state.(*DummyState)
	return st.TickAt
}

func (d *DummyPlugin) OnPlayerDisconnect(state game.State, playerID uuid.UUID, _ time.Time) (game.Transition, error) {
	st := state.(*DummyState)
	cp := *st
	cp.Disconnected = append(append([]uuid.UUID(nil), st.Disconnected...), playerID)
	return game.Transition{State: &cp, NextTickAt: cp.TickAt}, nil
}

func (d *DummyPlugin) OnPlayerReconnect(state game.State, _ uuid.UUID, _ time.Time) (game.Transition, error) {
	return game.Transition{State: state}, nil
}

func (d *DummyPlugin) ViewForPlayer(state game.State, viewerID uuid.UUID) (json.RawMessage, error) {
	st := state.(*DummyState)
	return json.Marshal(map[string]any{
		"viewer":   viewerID.String(),
		"score":    st.Score,
		"finished": st.Finished,
	})
}

func (d *DummyPlugin) MatchResult(state game.State) (*game.MatchResult, bool) {
	st := state.(*DummyState)
	if !st.Finished {
		return nil, false
	}
	players := make([]game.PlayerResult, len(st.Players))
	for i, id := range st.Players {
		players[i] = game.PlayerResult{
			UserID: id,
			Rank:   1,
			Score:  st.Score,
			Won:    true,
			Stats:  json.RawMessage(`{}`),
		}
	}
	return &game.MatchResult{Players: players, HasWinCondition: true}, true
}

func (d *DummyPlugin) MarshalState(state game.State) ([]byte, error) {
	return json.Marshal(state.(*DummyState))
}

func (d *DummyPlugin) UnmarshalState(data []byte) (game.State, error) {
	var st DummyState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (d *DummyPlugin) MergeExtraStats(existing, _ json.RawMessage) (json.RawMessage, error) {
	if len(existing) == 0 {
		return json.RawMessage(`{}`), nil
	}
	return existing, nil
}
