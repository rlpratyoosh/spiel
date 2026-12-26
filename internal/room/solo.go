package room

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/game"
	"spiel/internal/redisstore"
	"spiel/internal/stats"
)

func (m *Manager) StartOrResumeSolo(ctx context.Context, user auth.User, slug string, mode game.Mode, rawConfig json.RawMessage) (*SoloStartResult, error) {
	if mode != game.ModeSolo && mode != game.ModeDaily {
		return nil, apperr.New(apperr.CodeUnsupportedMode, "mode must be solo or daily")
	}
	if m.registry == nil {
		return nil, apperr.New(apperr.CodeInternalError, "game registry not initialized")
	}
	plugin, ok := m.registry.Get(slug)
	if !ok {
		return nil, apperr.New(apperr.CodeNotFound, "unknown game")
	}
	meta := plugin.Meta()
	if mode == game.ModeSolo && !meta.SupportsSolo {
		return nil, apperr.New(apperr.CodeUnsupportedMode, "game does not support solo mode")
	}
	if mode == game.ModeDaily && !meta.SupportsDaily {
		return nil, apperr.New(apperr.CodeUnsupportedMode, "game does not support daily mode")
	}

	validatedCfg, err := plugin.ValidateConfig(rawConfig)
	if err != nil {
		return nil, apperr.New(apperr.CodeInvalidConfig, err.Error())
	}

	now := time.Now().UTC()

	if mode == game.ModeDaily {
		return m.startOrResumeDaily(ctx, user, plugin, slug, validatedCfg, now)
	}

	// Non-daily solo cap enforcement.
	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		return nil, apperr.New(apperr.CodeInvalidRoomState, "server shutting down")
	}
	if len(m.solosByUser[user.ID]) >= MaxSoloSessions {
		m.mu.Unlock()
		return nil, apperr.New(apperr.CodeTooManySessions, "maximum active solo sessions reached")
	}
	m.mu.Unlock()

	sessionID := uuid.New()
	seed, err := game.RandomSeed()
	if err != nil {
		return nil, err
	}

	tr, err := plugin.NewMatch(game.MatchInitContext{
		MatchID: sessionID,
		Seed:    seed,
		Mode:    game.ModeSolo,
		Players: []game.MatchPlayer{{
			UserID:      user.ID,
			DisplayName: user.DisplayName,
			AvatarColor: user.AvatarColor,
		}},
		Config: validatedCfg,
		Now:    now,
	})
	if err != nil {
		return nil, err
	}

	matchBytes, err := plugin.MarshalState(tr.State)
	if err != nil {
		return nil, err
	}

	rec := redisstore.SoloRecord{
		SessionID:             sessionID,
		UserID:                user.ID,
		GameSlug:              slug,
		Mode:                  string(game.ModeSolo),
		Status:                redisstore.RoomStatusPlaying,
		Config:                validatedCfg,
		CurrentMatchID:        &sessionID,
		CurrentMatchSeed:      seed,
		CurrentMatchStartedAt: &now,
		SeenIDs:               []string{},
		Seq:                   1,
		CreatedAt:             now,
		UpdatedAt:             now,
	}

	if m.soloStore != nil {
		if err := m.soloStore.Create(ctx, rec, matchBytes); err != nil {
			return nil, apperr.Wrap(apperr.CodeRedisUnavailable, "failed to create solo session", err)
		}
	}

	actor := newSoloActor(m, rec, plugin, tr.State)
	actor.profiles[user.ID] = playerProfile{
		UserID:      user.ID,
		Username:    user.Username,
		DisplayName: user.DisplayName,
		AvatarColor: user.AvatarColor,
	}

	m.mu.Lock()
	m.solos[sessionID] = actor
	m.trackSoloLocked(user.ID, sessionID)
	m.mu.Unlock()

	actor.start(m.baseCtx)
	return &SoloStartResult{
		SessionID: sessionID,
		Resumed:   false,
	}, nil
}

// startOrResumeDaily reserves or resumes a daily challenge, returning
// daily_already_completed, daily_abandoned, or a resumed session handle.
func (m *Manager) startOrResumeDaily(ctx context.Context, user auth.User, plugin game.Plugin, slug string, validatedCfg json.RawMessage, now time.Time) (*SoloStartResult, error) {
	playDate := now.UTC().Format("2006-01-02")
	sessionID := uuid.New()
	seed := game.DailySeed(m.dailySalt, slug, playDate)

	tr, err := plugin.NewMatch(game.MatchInitContext{
		MatchID: sessionID,
		Seed:    seed,
		Mode:    game.ModeDaily,
		Players: []game.MatchPlayer{{
			UserID:      user.ID,
			DisplayName: user.DisplayName,
			AvatarColor: user.AvatarColor,
		}},
		Config: validatedCfg,
		Now:    now,
	})
	if err != nil {
		return nil, err
	}

	matchBytes, err := plugin.MarshalState(tr.State)
	if err != nil {
		return nil, err
	}

	rec := redisstore.SoloRecord{
		SessionID:             sessionID,
		UserID:                user.ID,
		GameSlug:              slug,
		Mode:                  string(game.ModeDaily),
		PlayDate:              playDate,
		Status:                redisstore.RoomStatusPlaying,
		Config:                validatedCfg,
		CurrentMatchID:        &sessionID,
		CurrentMatchSeed:      seed,
		CurrentMatchStartedAt: &now,
		Seq:                   1,
		CreatedAt:             now,
		UpdatedAt:             now,
	}

	// Step 1: Write initial Redis solo keys FIRST. On failure, return 503 with zero DB rows.
	if m.soloStore != nil {
		if err := m.soloStore.Create(ctx, rec, matchBytes); err != nil {
			return nil, apperr.Wrap(apperr.CodeRedisUnavailable, "failed to persist daily session", err)
		}
	}

	// Step 2: Atomically reserve daily_completions + matches in PostgreSQL.
	res, err := m.stats.ReserveDaily(ctx, stats.ReserveDailyInput{
		UserID:    user.ID,
		GameSlug:  slug,
		PlayDate:  playDate,
		MatchID:   sessionID,
		Seed:      seed,
		Config:    validatedCfg,
		StartedAt: now,
	})
	if err != nil {
		if m.soloStore != nil {
			_ = m.soloStore.Delete(ctx, sessionID)
		}
		return nil, err
	}

	// Step 3: Fresh reservation inserted.
	if res.Inserted {
		actor := newSoloActor(m, rec, plugin, tr.State)
		actor.profiles[user.ID] = playerProfile{
			UserID:      user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			AvatarColor: user.AvatarColor,
		}
		m.mu.Lock()
		m.solos[sessionID] = actor
		m.mu.Unlock()
		actor.start(m.baseCtx)
		return &SoloStartResult{
			SessionID: sessionID,
			Resumed:   false,
		}, nil
	}

	// Step 4: Conflict. Best-effort delete the unused Redis keys we just created.
	if m.soloStore != nil {
		_ = m.soloStore.Delete(ctx, sessionID)
	}

	switch res.ExistingStatus {
	case "finished":
		return nil, apperr.New(apperr.CodeDailyAlreadyCompleted, "daily challenge already completed today")
	case "abandoned":
		return nil, apperr.New(apperr.CodeDailyAbandoned, "daily challenge was abandoned")
	case "in_progress":
		if m.soloStore == nil {
			return nil, apperr.New(apperr.CodeRedisUnavailable, "redis unavailable")
		}
		bothExist, existsErr := m.soloStore.ExistsBoth(ctx, res.ExistingMatchID)
		if existsErr != nil {
			// Do NOT abandon on Redis errors.
			return nil, apperr.Wrap(apperr.CodeRedisUnavailable, "failed to verify daily session state", existsErr)
		}
		if bothExist {
			return &SoloStartResult{
				SessionID: res.ExistingMatchID,
				Resumed:   true,
			}, nil
		}
		if err := m.stats.AbandonDailyIfMissing(ctx, user.ID, slug, playDate, res.ExistingMatchID); err != nil {
			return nil, err
		}
		return nil, apperr.New(apperr.CodeDailyAbandoned, "daily session expired and was abandoned")
	default:
		return nil, apperr.New(apperr.CodeInvalidRoomState, "unexpected daily status")
	}
}

func (m *Manager) JoinSolo(ctx context.Context, sessionID uuid.UUID, user auth.User) (*RoomSnapshot, string, error) {
	actor, ok := m.GetSoloActor(sessionID)
	if !ok {
		return nil, "", apperr.New(apperr.CodeRoomNotFound, "session not found")
	}
	actor.mu.Lock()
	if actor.soloRec.UserID != user.ID {
		actor.mu.Unlock()
		return nil, "", apperr.New(apperr.CodeForbidden, "not session owner")
	}
	actor.profiles[user.ID] = playerProfile{
		UserID:      user.ID,
		Username:    user.Username,
		DisplayName: user.DisplayName,
		AvatarColor: user.AvatarColor,
	}
	actor.mu.Unlock()

	snap, ch := actor.SnapshotFor(user.ID)
	return snap, ch, nil
}

func (m *Manager) GetSoloActor(sessionID uuid.UUID) (*Actor, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.solos[sessionID]
	return a, ok
}
