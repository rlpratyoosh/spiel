package room

import (
	"context"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
	"spiel/internal/redisstore"
)

// Recover rehydrates multiplayer rooms and solo/daily sessions from Redis using SCAN.
// Multiplayer connected seats are reset to reconnecting with DisconnectedAt = now and TabCount = 0.
// Solo/daily sessions are exempt from grace forfeit. Overdue timers are advanced via OnTick.
func (m *Manager) Recover(ctx context.Context) error {
	now := time.Now().UTC()

	if m.roomStore != nil {
		codes, err := m.roomStore.ScanRoomCodes(ctx)
		if err != nil {
			return err
		}
		for _, code := range codes {
			if err := m.recoverRoom(ctx, code, now); err != nil && m.logger != nil {
				m.logger.Warn("discarding corrupted room snapshot during recovery", "room_code", code, "err", err)
				_ = m.roomStore.DeleteRoom(ctx, code)
			}
		}
	}

	if m.soloStore != nil {
		ids, err := m.soloStore.ScanSessionIDs(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := m.recoverSolo(ctx, id, now); err != nil && m.logger != nil {
				m.logger.Warn("discarding corrupted solo snapshot during recovery", "session_id", id, "err", err)
				_ = m.soloStore.Delete(ctx, id)
			}
		}
	}

	return nil
}

func (m *Manager) recoverRoom(ctx context.Context, code string, now time.Time) error {
	rec, err := m.roomStore.LoadRoom(ctx, code)
	if err != nil {
		return err
	}
	players, err := m.roomStore.LoadPlayers(ctx, code)
	if err != nil {
		return err
	}
	kicks, err := m.roomStore.LoadKicks(ctx, code)
	if err != nil {
		return err
	}

	// Reset connected seats to reconnecting with DisconnectedAt = now and TabCount = 0.
	for id, seat := range players {
		disc := now
		seat.TabCount = 0
		if seat.Status == redisstore.SeatConnected {
			seat.Status = redisstore.SeatReconnecting
			seat.DisconnectedAt = &disc
		} else if seat.Status == redisstore.SeatReconnecting && seat.DisconnectedAt == nil {
			seat.DisconnectedAt = &disc
		}
		players[id] = seat
	}

	var plugin game.Plugin
	var state game.State
	if rec.SelectedGame != "" && m.registry != nil {
		if p, ok := m.registry.Get(rec.SelectedGame); ok {
			plugin = p
		}
	}

	if rec.Status == redisstore.RoomStatusPlaying && plugin != nil {
		rawState, loadErr := m.roomStore.LoadMatchState(ctx, code)
		if loadErr != nil {
			return loadErr
		}
		st, unmarshalErr := plugin.UnmarshalState(rawState)
		if unmarshalErr != nil {
			return unmarshalErr
		}
		state = advanceOverdueTicks(plugin, stateFrom(st), now)
	}

	// Preserve CurrentMatchID, CurrentMatchSeed, CurrentMatchStartedAt on rec.
	_ = rec.CurrentMatchID
	_ = rec.CurrentMatchSeed
	_ = rec.CurrentMatchStartedAt

	actor := newRoomActor(m, *rec, players, kicks, plugin, state)
	m.hydrateProfiles(ctx, actor, playerIDs(players))

	m.mu.Lock()
	m.rooms[code] = actor
	m.trackHostedLocked(rec.HostID, code)
	m.mu.Unlock()

	actor.start(m.baseCtx)
	return nil
}

func (m *Manager) recoverSolo(ctx context.Context, sessionID uuid.UUID, now time.Time) error {
	rec, err := m.soloStore.Load(ctx, sessionID)
	if err != nil {
		return err
	}
	if m.registry == nil {
		return nil
	}
	plugin, ok := m.registry.Get(rec.GameSlug)
	if !ok {
		return nil
	}

	rawState, err := m.soloStore.LoadMatchState(ctx, sessionID)
	if err != nil {
		return err
	}
	state, err := plugin.UnmarshalState(rawState)
	if err != nil {
		return err
	}

	if rec.Status == redisstore.RoomStatusPlaying {
		state = advanceOverdueTicks(plugin, state, now)
	}

	// Preserve CurrentMatchID, CurrentMatchSeed, CurrentMatchStartedAt on rec.
	_ = rec.CurrentMatchID
	_ = rec.CurrentMatchSeed
	_ = rec.CurrentMatchStartedAt

	actor := newSoloActor(m, *rec, plugin, state)
	m.hydrateProfiles(ctx, actor, []uuid.UUID{rec.UserID})

	m.mu.Lock()
	m.solos[sessionID] = actor
	if rec.Mode != string(game.ModeDaily) {
		m.trackSoloLocked(rec.UserID, sessionID)
	}
	m.mu.Unlock()

	actor.start(m.baseCtx)
	return nil
}

func advanceOverdueTicks(plugin game.Plugin, state game.State, now time.Time) game.State {
	for {
		next := plugin.NextTickAt(state)
		if next == nil || next.After(now) {
			break
		}
		tr, err := plugin.OnTick(state, now)
		if err != nil {
			break
		}
		state = tr.State
		if tr.Finished {
			break
		}
	}
	return state
}

func stateFrom(st game.State) game.State {
	return st
}

func playerIDs(players map[uuid.UUID]redisstore.PlayerSeat) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(players))
	for id := range players {
		ids = append(ids, id)
	}
	return ids
}

func (m *Manager) hydrateProfiles(ctx context.Context, actor *Actor, ids []uuid.UUID) {
	if m.lookupUsers == nil || len(ids) == 0 {
		return
	}
	users, err := m.lookupUsers(ctx, ids)
	if err != nil {
		return
	}
	for id, u := range users {
		actor.profiles[id] = playerProfile{
			UserID:      u.ID,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			AvatarColor: u.AvatarColor,
		}
	}
}
