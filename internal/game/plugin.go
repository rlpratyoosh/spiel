package game

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Plugin interface {
	Meta() Metadata
	ConfigSchema() []ConfigField
	ValidateConfig(raw json.RawMessage) (json.RawMessage, error)

	NewMatch(ctx MatchInitContext) (Transition, error)
	HandleAction(state State, playerID uuid.UUID, action Action, now time.Time) (Transition, error)
	OnTick(state State, now time.Time) (Transition, error)
	NextTickAt(state State) *time.Time
	OnPlayerDisconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)
	OnPlayerReconnect(state State, playerID uuid.UUID, now time.Time) (Transition, error)

	ViewForPlayer(state State, viewerID uuid.UUID) (json.RawMessage, error)
	MatchResult(state State) (*MatchResult, bool)
	MergeExtraStats(existing json.RawMessage, playerStats json.RawMessage) (json.RawMessage, error)

	MarshalState(state State) ([]byte, error)
	UnmarshalState(data []byte) (State, error)
}
