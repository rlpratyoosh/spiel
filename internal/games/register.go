package games

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"spiel/internal/dataset"
	"spiel/internal/game"
)

var ErrNotImplemented = errors.New("not implemented")

type placeholderPlugin struct {
	slug string
}

func (p placeholderPlugin) Meta() game.Metadata {
	return game.Metadata{Slug: p.slug}
}

func (p placeholderPlugin) ConfigSchema() []game.ConfigField {
	return nil
}

func (p placeholderPlugin) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	return nil, ErrNotImplemented
}

func (p placeholderPlugin) NewMatch(ctx game.MatchInitContext) (game.Transition, error) {
	return game.Transition{}, ErrNotImplemented
}

func (p placeholderPlugin) HandleAction(state game.State, playerID uuid.UUID, action game.Action, now time.Time) (game.Transition, error) {
	return game.Transition{}, ErrNotImplemented
}

func (p placeholderPlugin) OnTick(state game.State, now time.Time) (game.Transition, error) {
	return game.Transition{}, ErrNotImplemented
}

func (p placeholderPlugin) NextTickAt(state game.State) *time.Time {
	return nil
}

func (p placeholderPlugin) OnPlayerDisconnect(state game.State, playerID uuid.UUID, now time.Time) (game.Transition, error) {
	return game.Transition{}, ErrNotImplemented
}

func (p placeholderPlugin) OnPlayerReconnect(state game.State, playerID uuid.UUID, now time.Time) (game.Transition, error) {
	return game.Transition{}, ErrNotImplemented
}

func (p placeholderPlugin) ViewForPlayer(state game.State, viewerID uuid.UUID) (json.RawMessage, error) {
	return nil, ErrNotImplemented
}

func (p placeholderPlugin) MatchResult(state game.State) (*game.MatchResult, bool) {
	return nil, false
}

func (p placeholderPlugin) MergeExtraStats(existing json.RawMessage, playerStats json.RawMessage) (json.RawMessage, error) {
	return nil, ErrNotImplemented
}

func (p placeholderPlugin) MarshalState(state game.State) ([]byte, error) {
	return nil, ErrNotImplemented
}

func (p placeholderPlugin) UnmarshalState(data []byte) (game.State, error) {
	return nil, ErrNotImplemented
}

func RegisterAll(reg *game.Registry, bundle *dataset.Bundle) error {
	if reg == nil {
		return errors.New("registry must not be nil")
	}
	if bundle == nil {
		return errors.New("dataset bundle must not be nil")
	}
	for _, slug := range []string{"higherlower", "krillion", "wordbomb", "wordle"} {
		if err := reg.Register(placeholderPlugin{slug: slug}); err != nil {
			return err
		}
	}
	return nil
}
