package stats

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
)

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

type Service struct {
	store    *Store
	registry *game.Registry
}

func NewService(store *Store, registry *game.Registry) *Service {
	return &Service{
		store:    store,
		registry: registry,
	}
}

func (s *Service) FinishMatch(ctx context.Context, in FinishMatchInput) (FinishMatchOutput, error) {
	if s == nil || s.store == nil {
		return FinishMatchOutput{}, errors.New("stats store not initialized")
	}
	if in.MergeExtra == nil && s.registry != nil {
		if plugin, ok := s.registry.Get(in.GameSlug); ok {
			in.MergeExtra = plugin.MergeExtraStats
		}
	}
	return s.store.FinishMatch(ctx, in)
}

func (s *Service) AbandonMatch(ctx context.Context, matchID uuid.UUID, finishedAt time.Time) error {
	if s == nil || s.store == nil {
		return errors.New("stats store not initialized")
	}
	return s.store.AbandonMatch(ctx, matchID, finishedAt)
}

func (s *Service) ReserveDaily(ctx context.Context, in ReserveDailyInput) (ReserveDailyResult, error) {
	if s == nil || s.store == nil {
		return ReserveDailyResult{}, errors.New("stats store not initialized")
	}
	return s.store.ReserveDaily(ctx, in)
}

func (s *Service) AbandonDailyIfMissing(ctx context.Context, userID uuid.UUID, gameSlug, playDate string, matchID uuid.UUID) error {
	if s == nil || s.store == nil {
		return errors.New("stats store not initialized")
	}
	return s.store.AbandonDailyIfMissing(ctx, userID, gameSlug, playDate, matchID)
}

func (s *Service) GetMe(ctx context.Context, userID uuid.UUID, now time.Time, limit int) ([]GameStatRow, []RecentMatchRow, error) {
	if s == nil || s.store == nil {
		return nil, nil, errors.New("stats store not initialized")
	}
	todayUTC := now.UTC().Format("2006-01-02")
	return s.store.GetUserStats(ctx, userID, todayUTC, limit)
}

func (s *Service) GetLeaderboard(ctx context.Context, gameSlug string) ([]LeaderboardEntry, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("stats store not initialized")
	}
	return s.store.GetLeaderboard(ctx, gameSlug)
}
