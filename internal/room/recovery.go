package room

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/game"
	"spiel/internal/redisstore"
)

type corruptSnapshotError struct {
	err error
}

func (e corruptSnapshotError) Error() string { return e.err.Error() }
func (e corruptSnapshotError) Unwrap() error { return e.err }

func isCorruptSnapshot(err error) bool {
	var ce corruptSnapshotError
	return errors.As(err, &ce)
}

func isTransientRedisError(err error) bool {
	if err == nil {
		return false
	}
	if ae, ok := apperr.As(err); ok && ae.Code == apperr.CodeRedisUnavailable {
		return !redisstore.IsNotFound(err)
	}
	return false
}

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
			if err := m.recoverRoom(ctx, code, now); err != nil {
				if isCorruptSnapshot(err) {
					if m.logger != nil {
						m.logger.Warn("discarding corrupted room snapshot during recovery", "room_code", code, "err", err)
					}
					_ = m.roomStore.DeleteRoom(ctx, code)
				} else if m.logger != nil {
					m.logger.Warn("skipping room recovery due to transient error", "room_code", code, "err", err)
				}
			}
		}
	}

	if m.soloStore != nil {
		ids, err := m.soloStore.ScanSessionIDs(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := m.recoverSolo(ctx, id, now); err != nil {
				if isCorruptSnapshot(err) {
					if m.logger != nil {
						m.logger.Warn("discarding corrupted solo snapshot during recovery", "session_id", id, "err", err)
					}
					_ = m.soloStore.Delete(ctx, id)
				} else if m.logger != nil {
					m.logger.Warn("skipping solo recovery due to transient error", "session_id", id, "err", err)
				}
			}
		}
	}

	return nil
}

func (m *Manager) recoverRoom(ctx context.Context, code string, now time.Time) error {
	rec, err := m.roomStore.LoadRoom(ctx, code)
	if err != nil {
		if redisstore.IsNotFound(err) {
			return corruptSnapshotError{err: err}
		}
		if !isTransientRedisError(err) {
			return corruptSnapshotError{err: err}
		}
		return err
	}
	players, err := m.roomStore.LoadPlayers(ctx, code)
	if err != nil {
		if !isTransientRedisError(err) {
			return corruptSnapshotError{err: err}
		}
		return err
	}
	kicks, err := m.roomStore.LoadKicks(ctx, code)
	if err != nil {
		if !isTransientRedisError(err) {
			return corruptSnapshotError{err: err}
		}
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

	var pendingFinish bool
	if rec.Status == redisstore.RoomStatusPlaying && plugin != nil {
		rawState, loadErr := m.roomStore.LoadMatchState(ctx, code)
		if loadErr != nil {
			if redisstore.IsNotFound(loadErr) || !isTransientRedisError(loadErr) {
				return corruptSnapshotError{err: loadErr}
			}
			return loadErr
		}
		st, unmarshalErr := plugin.UnmarshalState(rawState)
		if unmarshalErr != nil {
			return corruptSnapshotError{err: fmt.Errorf("unmarshal room %s match state: %w", code, unmarshalErr)}
		}
		state, pendingFinish = advanceOverdueTicks(plugin, st, now)
	}

	actor := newRoomActor(m, *rec, players, kicks, plugin, state)
	actor.pendingFinish = pendingFinish
	actor.needsRecoveryTimers = true
	m.hydrateProfiles(ctx, actor, playerIDs(players))

	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		return nil
	}
	m.rooms[code] = actor
	m.trackHostedLocked(rec.HostID, code)
	actor.start(m.baseCtx)
	m.mu.Unlock()

	return nil
}

func (m *Manager) recoverSolo(ctx context.Context, sessionID uuid.UUID, now time.Time) error {
	rec, err := m.soloStore.Load(ctx, sessionID)
	if err != nil {
		if redisstore.IsNotFound(err) || !isTransientRedisError(err) {
			return corruptSnapshotError{err: err}
		}
		return err
	}
	if m.registry == nil {
		return nil
	}
	plugin, ok := m.registry.Get(rec.GameSlug)
	if !ok {
		return nil
	}

	var state game.State
	var pendingFinish bool
	rawState, err := m.soloStore.LoadMatchState(ctx, sessionID)
	if err != nil {
		if redisstore.IsNotFound(err) && rec.Status == redisstore.RoomStatusPostMatch {
			// Postmatch solo sessions may have no active match key; preserve SeenIDs.
			rawState = nil
		} else if redisstore.IsNotFound(err) || !isTransientRedisError(err) {
			return corruptSnapshotError{err: err}
		} else {
			return err
		}
	}
	if len(rawState) > 0 {
		state, err = plugin.UnmarshalState(rawState)
		if err != nil {
			return corruptSnapshotError{err: fmt.Errorf("unmarshal solo %s match state: %w", sessionID, err)}
		}
	}

	if rec.Status == redisstore.RoomStatusPlaying && state != nil {
		state, pendingFinish = advanceOverdueTicks(plugin, state, now)
	}

	actor := newSoloActor(m, *rec, plugin, state)
	actor.pendingFinish = pendingFinish
	m.hydrateProfiles(ctx, actor, []uuid.UUID{rec.UserID})

	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		return nil
	}
	m.solos[sessionID] = actor
	if rec.Mode != string(game.ModeDaily) {
		m.trackSoloLocked(rec.UserID, sessionID)
	}
	actor.start(m.baseCtx)
	m.mu.Unlock()

	return nil
}

const maxRecoveryTicks = 10000

func advanceOverdueTicks(plugin game.Plugin, state game.State, now time.Time) (game.State, bool) {
	var next *time.Time = plugin.NextTickAt(state)
	for i := 0; i < maxRecoveryTicks; i++ {
		if next == nil || next.After(now) {
			break
		}
		prev := *next
		tr, err := plugin.OnTick(state, now)
		if err != nil {
			break
		}
		state = tr.State
		if tr.Finished {
			return state, true
		}
		if tr.NextTickAt != nil {
			next = tr.NextTickAt
		} else {
			next = plugin.NextTickAt(state)
		}
		if next != nil && next.Equal(prev) {
			break
		}
	}
	return state, false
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
