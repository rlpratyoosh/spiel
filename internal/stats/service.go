package stats

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

var ErrNotImplemented = errors.New("not implemented")

type ReserveDailyInput struct {
	UserID    uuid.UUID
	GameSlug  string
	PlayDate  string
	MatchID   uuid.UUID
	Seed      int64
	Config    json.RawMessage
	StartedAt time.Time
}

type ReserveDailyResult struct {
	Inserted        bool
	ExistingMatchID uuid.UUID
	ExistingStatus  string
}

type FinishMatchInput struct {
	MatchID    uuid.UUID
	GameSlug   string
	Mode       game.Mode
	RoomCode   *string
	Seed       int64
	Config     json.RawMessage
	StartedAt  time.Time
	FinishedAt time.Time
	PlayDate   string
	Result     *game.MatchResult
	MergeExtra func(existing, playerStats json.RawMessage) (json.RawMessage, error)
}

type FinishMatchOutput struct {
	Persisted       bool
	PersonalStreaks map[uuid.UUID]int
}

type Service struct{}

func (s *Service) FinishMatch(ctx context.Context, in FinishMatchInput) (FinishMatchOutput, error) {
	return FinishMatchOutput{}, ErrNotImplemented
}
