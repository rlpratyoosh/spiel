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

	if mode == game.ModeDaily {
		// Daily runs ignore client-supplied config to enforce uniform leaderboard defaults.
		defaultCfg, err := plugin.ValidateConfig(json.RawMessage(`{}`))
		if err != nil {
			return nil, apperr.New(apperr.CodeInvalidConfig, err.Error())
		}
		now := time.Now().UTC()
		return m.startOrResumeDaily(ctx, user, plugin, slug, defaultCfg, now)
	}

	validatedCfg, err := plugin.ValidateConfig(rawConfig)
	if err != nil {
		return nil, apperr.New(apperr.CodeInvalidConfig, err.Error())
	}

	now := time.Now().UTC()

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
	if m.shuttingDown {
		m.mu.Unlock()
		if m.soloStore != nil {
			_ = m.soloStore.Delete(ctx, sessionID)
		}
		return nil, apperr.New(apperr.CodeInvalidRoomState, "server shutting down")
	}
	if len(m.solosByUser[user.ID]) >= MaxSoloSessions {
		m.mu.Unlock()
		if m.soloStore != nil {
			_ = m.soloStore.Delete(ctx, sessionID)
		}
		return nil, apperr.New(apperr.CodeTooManySessions, "maximum active solo sessions reached")
	}
	m.solos[sessionID] = actor
	m.trackSoloLocked(user.ID, sessionID)
	actor.start(m.baseCtx)
	m.mu.Unlock()

	return &SoloStartResult{
		SessionID: sessionID,
		Resumed:   false,
	}, nil
}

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
		if m.shuttingDown {
			m.mu.Unlock()
			if m.soloStore != nil {
				_ = m.soloStore.Delete(ctx, sessionID)
			}
			return nil, apperr.New(apperr.CodeInvalidRoomState, "server shutting down")
		}
		m.solos[sessionID] = actor
		actor.start(m.baseCtx)
		m.mu.Unlock()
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
			if _, live := m.GetSoloActor(res.ExistingMatchID); !live {
				if err := m.recoverSolo(ctx, res.ExistingMatchID, now); err != nil {
					return nil, err
				}
			}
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

	resCh := make(chan joinResult, 1)
	actor.EnqueueControl(ControlCommand{
		Kind:   CtrlJoin,
		UserID: user.ID,
		User:   user,
		At:     time.Now().UTC(),
		JoinCh: resCh,
	})
	select {
	case res := <-resCh:
		return res.snap, res.channel, res.err
	case <-actor.done:
		return nil, "", apperr.New(apperr.CodeRoomNotFound, "session closed")
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

func (m *Manager) GetSoloActor(sessionID uuid.UUID) (*Actor, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.solos[sessionID]
	return a, ok
}
