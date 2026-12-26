package room

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/game"
	"spiel/internal/redisstore"
	"spiel/internal/stats"
)

type Actor struct {
	manager   *Manager
	mode      game.Mode
	code      string
	sessionID *uuid.UUID
	channel   string

	mu       sync.RWMutex
	roomRec  redisstore.RoomRecord
	soloRec  redisstore.SoloRecord
	players  map[uuid.UUID]redisstore.PlayerSeat
	profiles map[uuid.UUID]playerProfile
	kicks    map[uuid.UUID]time.Time
	plugin   game.Plugin
	state    game.State

	nextTickAt   *time.Time
	graceTimers  map[uuid.UUID]*time.Timer
	allDiscTimer *time.Timer
	idleTimer    *time.Timer
	closed       bool

	actionCh chan ActionCommand

	ctrlMu       sync.Mutex
	controlQueue []ControlCommand
	controlWake  chan struct{}

	done   chan struct{}
	logger *slog.Logger
}

type playerProfile struct {
	UserID      uuid.UUID
	Username    string
	DisplayName string
	AvatarColor string
}

type serverEnvelope struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

func newRoomActor(
	m *Manager,
	rec redisstore.RoomRecord,
	players map[uuid.UUID]redisstore.PlayerSeat,
	kicks map[uuid.UUID]time.Time,
	plugin game.Plugin,
	state game.State,
) *Actor {
	if rec.SessionScores == nil {
		rec.SessionScores = make(map[uuid.UUID]int)
	}
	if players == nil {
		players = make(map[uuid.UUID]redisstore.PlayerSeat)
	}
	if kicks == nil {
		kicks = make(map[uuid.UUID]time.Time)
	}
	return &Actor{
		manager:     m,
		mode:        game.ModeMultiplayer,
		code:        rec.Code,
		channel:     redisstore.RoomEventsChannel(rec.Code),
		roomRec:     rec,
		players:     players,
		profiles:    make(map[uuid.UUID]playerProfile),
		kicks:       kicks,
		plugin:      plugin,
		state:       state,
		graceTimers: make(map[uuid.UUID]*time.Timer),
		actionCh:    make(chan ActionCommand, ActionQueueCap),
		controlWake: make(chan struct{}, 1),
		done:        make(chan struct{}),
		logger:      m.logger,
	}
}

func newSoloActor(
	m *Manager,
	rec redisstore.SoloRecord,
	plugin game.Plugin,
	state game.State,
) *Actor {
	id := rec.SessionID
	mode := game.Mode(rec.Mode)
	if mode == "" {
		mode = game.ModeSolo
	}
	return &Actor{
		manager:     m,
		mode:        mode,
		sessionID:   &id,
		channel:     redisstore.SoloEventsChannel(id.String()),
		soloRec:     rec,
		players:     make(map[uuid.UUID]redisstore.PlayerSeat),
		profiles:    make(map[uuid.UUID]playerProfile),
		kicks:       make(map[uuid.UUID]time.Time),
		plugin:      plugin,
		state:       state,
		graceTimers: make(map[uuid.UUID]*time.Timer),
		actionCh:    make(chan ActionCommand, ActionQueueCap),
		controlWake: make(chan struct{}, 1),
		done:        make(chan struct{}),
		logger:      m.logger,
	}
}

func (a *Actor) EnqueueAction(cmd ActionCommand) error {
	select {
	case a.actionCh <- cmd:
		return nil
	default:
		return apperr.New(apperr.CodeActorOverloaded, "room is busy, try again")
	}
}

func (a *Actor) EnqueueControl(cmd ControlCommand) {
	a.ctrlMu.Lock()
	a.controlQueue = append(a.controlQueue, cmd)
	a.ctrlMu.Unlock()

	select {
	case a.controlWake <- struct{}{}:
	default:
	}
}

func (a *Actor) popControl() (ControlCommand, bool) {
	a.ctrlMu.Lock()
	defer a.ctrlMu.Unlock()
	if len(a.controlQueue) == 0 {
		return ControlCommand{}, false
	}
	cmd := a.controlQueue[0]
	a.controlQueue[0] = ControlCommand{}
	a.controlQueue = a.controlQueue[1:]
	return cmd, true
}

func (a *Actor) drainControls(ctx context.Context) bool {
	for {
		cmd, ok := a.popControl()
		if !ok {
			return false
		}
		stop := a.handleControl(ctx, cmd)
		if cmd.Done != nil {
			cmd.Done <- nil
		}
		if stop {
			return true
		}
	}
}

func (a *Actor) start(ctx context.Context) {
	a.manager.actorWG.Add(1)
	go func() {
		defer a.manager.actorWG.Done()
		defer close(a.done)
		a.run(ctx)
	}()
}

func (a *Actor) run(ctx context.Context) {
	defer a.stopAllTimers()

	a.resetIdleTimer()
	if a.plugin != nil && a.state != nil {
		a.nextTickAt = a.plugin.NextTickAt(a.state)
	}

	var tickTimer *time.Timer
	defer func() {
		if tickTimer != nil {
			tickTimer.Stop()
		}
	}()

	for {
		// Priority 1: drain unbounded FIFO controlQueue before anything else.
		if a.drainControls(ctx) {
			return
		}

		// Program next tick timer if active.
		var tickCh <-chan time.Time
		if a.nextTickAt != nil && a.currentStatus() == redisstore.RoomStatusPlaying {
			wait := time.Until(*a.nextTickAt)
			if wait < 0 {
				wait = 0
			}
			if tickTimer == nil {
				tickTimer = time.NewTimer(wait)
			} else {
				if !tickTimer.Stop() {
					select {
					case <-tickTimer.C:
					default:
					}
				}
				tickTimer.Reset(wait)
			}
			tickCh = tickTimer.C
		} else if tickTimer != nil {
			tickTimer.Stop()
		}

		// Priority 2: controlWake, then tick timer, then bounded actionCh.
		select {
		case <-ctx.Done():
			a.handleShutdown(context.Background())
			return
		case <-a.controlWake:
			continue
		case now := <-tickCh:
			a.handleTick(ctx, now.UTC())
		case cmd := <-a.actionCh:
			// Check controlQueue first before running a queued action.
			if a.drainControls(ctx) {
				if cmd.ReplyCh != nil {
					cmd.ReplyCh <- apperr.New(apperr.CodeInvalidRoomState, "room closed")
				}
				return
			}
			a.handleAction(ctx, cmd)
		}
	}
}

func (a *Actor) stopAllTimers() {
	for id, tm := range a.graceTimers {
		tm.Stop()
		delete(a.graceTimers, id)
	}
	if a.allDiscTimer != nil {
		a.allDiscTimer.Stop()
		a.allDiscTimer = nil
	}
	if a.idleTimer != nil {
		a.idleTimer.Stop()
		a.idleTimer = nil
	}
}

func (a *Actor) resetIdleTimer() {
	if a.manager.roomIdleTTL <= 0 {
		return
	}
	if a.idleTimer != nil {
		a.idleTimer.Stop()
	}
	a.idleTimer = time.AfterFunc(a.manager.roomIdleTTL, func() {
		a.EnqueueControl(ControlCommand{
			Kind: CtrlShutdown,
			At:   time.Now().UTC(),
		})
	})
}

func (a *Actor) currentStatus() redisstore.RoomStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.mode == game.ModeMultiplayer {
		return a.roomRec.Status
	}
	return a.soloRec.Status
}

func (a *Actor) handleControl(ctx context.Context, cmd ControlCommand) bool {
	now := cmd.At.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	switch cmd.Kind {
	case CtrlTick:
		a.handleTick(ctx, now)
	case CtrlUserConnected:
		a.handleUserConnected(ctx, cmd.UserID, now)
	case CtrlUserDisconnected:
		a.handleUserDisconnected(ctx, cmd.UserID, now)
	case CtrlGraceExpired:
		a.handleGraceExpired(ctx, cmd.UserID, now)
	case CtrlLeave:
		return a.handleLeave(ctx, cmd.UserID, now)
	case CtrlKick:
		a.handleKick(ctx, cmd.UserID, now)
	case CtrlUserDeleted:
		return a.handleUserDeleted(ctx, cmd.UserID, now)
	case CtrlShutdown:
		a.handleShutdown(ctx)
		return true
	}
	return false
}

func (a *Actor) handleShutdown(ctx context.Context) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	a.mu.Unlock()

	_ = a.checkpointCurrent(ctx)
	if a.mode == game.ModeMultiplayer {
		a.manager.unregisterRoom(a.code, a.roomRec.HostID)
	} else if a.sessionID != nil {
		a.manager.unregisterSolo(*a.sessionID, a.soloRec.UserID)
	}
}

func (a *Actor) handleTick(ctx context.Context, now time.Time) {
	if a.plugin == nil || a.state == nil || a.currentStatus() != redisstore.RoomStatusPlaying {
		a.nextTickAt = nil
		return
	}
	tr, err := a.plugin.OnTick(a.state, now)
	if err != nil {
		a.logWarn("plugin OnTick failed", "err", err)
		a.nextTickAt = a.plugin.NextTickAt(a.state)
		return
	}
	a.applyTransition(ctx, tr, now, nil)
}

func (a *Actor) handleUserConnected(ctx context.Context, userID uuid.UUID, now time.Time) {
	a.resetIdleTimer()

	if a.mode != game.ModeMultiplayer {
		if a.soloRec.UserID != userID {
			return
		}
		if a.plugin != nil && a.state != nil && a.soloRec.Status == redisstore.RoomStatusPlaying {
			tr, err := a.plugin.OnPlayerReconnect(a.state, userID, now)
			if err == nil {
				a.applyTransition(ctx, tr, now, &userID)
			}
		}
		return
	}

	// Cancel any pending reconnect grace and all-disconnected timers.
	if tm, ok := a.graceTimers[userID]; ok {
		tm.Stop()
		delete(a.graceTimers, userID)
	}
	if a.allDiscTimer != nil {
		a.allDiscTimer.Stop()
		a.allDiscTimer = nil
	}

	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok {
		a.mu.Unlock()
		return
	}
	seat.TabCount++
	seat.DisconnectedAt = nil
	if seat.Status == redisstore.SeatReconnecting {
		seat.Status = redisstore.SeatConnected
	}
	a.players[userID] = seat
	playing := a.roomRec.Status == redisstore.RoomStatusPlaying
	a.mu.Unlock()

	if playing && a.plugin != nil && a.state != nil {
		tr, err := a.plugin.OnPlayerReconnect(a.state, userID, now)
		if err == nil {
			a.applyTransition(ctx, tr, now, nil)
			return
		}
	}

	if err := a.checkpointAndBump(ctx); err != nil {
		a.publishError(ctx, &userID, apperr.CodeRedisUnavailable, "failed to persist connection state")
		return
	}
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) handleUserDisconnected(ctx context.Context, userID uuid.UUID, now time.Time) {
	// Solo and daily sessions are exempt from reconnect grace forfeit and all-disconnected abandon timers.
	if a.mode == game.ModeSolo || a.mode == game.ModeDaily {
		if a.plugin != nil && a.state != nil && a.soloRec.Status == redisstore.RoomStatusPlaying {
			tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now)
			if err == nil {
				a.applyTransition(ctx, tr, now, nil)
			}
		}
		return
	}

	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok {
		a.mu.Unlock()
		return
	}
	if seat.TabCount > 0 {
		seat.TabCount--
	}
	if seat.TabCount > 0 {
		a.players[userID] = seat
		a.mu.Unlock()
		return
	}

	seat.DisconnectedAt = &now
	if seat.Status == redisstore.SeatConnected {
		seat.Status = redisstore.SeatReconnecting
	}
	a.players[userID] = seat
	a.maybeMigrateHostLocked()
	playing := a.roomRec.Status == redisstore.RoomStatusPlaying
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.Unlock()

	// Start per-user reconnect grace timer for multiplayer.
	if grace := a.manager.reconnectGrace; grace > 0 {
		if old, exists := a.graceTimers[userID]; exists {
			old.Stop()
		}
		uid := userID
		a.graceTimers[userID] = time.AfterFunc(grace, func() {
			a.EnqueueControl(ControlCommand{
				Kind:   CtrlGraceExpired,
				UserID: uid,
				At:     time.Now().UTC(),
			})
		})
	}

	// Start all-disconnected mid-match abandon timer for multiplayer.
	if playing && allDisc && a.allDiscTimer == nil && a.manager.reconnectGrace > 0 {
		a.allDiscTimer = time.AfterFunc(a.manager.reconnectGrace, func() {
			a.EnqueueControl(ControlCommand{
				Kind: CtrlShutdown,
				At:   time.Now().UTC(),
			})
		})
	}

	if playing && a.plugin != nil && a.state != nil {
		tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now)
		if err == nil {
			a.applyTransition(ctx, tr, now, nil)
			return
		}
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) handleGraceExpired(ctx context.Context, userID uuid.UUID, now time.Time) {
	if a.mode != game.ModeMultiplayer {
		return
	}
	delete(a.graceTimers, userID)

	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok || seat.TabCount > 0 || seat.Status != redisstore.SeatReconnecting {
		a.mu.Unlock()
		return
	}
	status := a.roomRec.Status
	if status == redisstore.RoomStatusPlaying {
		seat.Status = redisstore.SeatForfeited
		a.players[userID] = seat
	} else {
		delete(a.players, userID)
	}
	a.maybeMigrateHostLocked()
	remaining := len(a.players)
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.Unlock()

	if status == redisstore.RoomStatusPlaying && a.plugin != nil && a.state != nil {
		tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now)
		if err == nil {
			a.applyTransition(ctx, tr, now, nil)
		}
		if allDisc {
			// All multiplayer players disconnected past grace: abandon match cleanly.
			a.abandonMultiplayerMatch(ctx)
			return
		}
	} else if remaining == 0 {
		a.handleShutdown(ctx)
		return
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) abandonMultiplayerMatch(ctx context.Context) {
	a.mu.Lock()
	a.roomRec.Status = redisstore.RoomStatusPostMatch
	a.mu.Unlock()
	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) handleLeave(ctx context.Context, userID uuid.UUID, now time.Time) bool {
	if a.mode == game.ModeSolo {
		a.handleShutdown(ctx)
		if a.sessionID != nil && a.manager.soloStore != nil {
			_ = a.manager.soloStore.Delete(ctx, *a.sessionID)
		}
		return true
	}
	if a.mode == game.ModeDaily {
		// Daily sessions keep their reservation in PostgreSQL and are exempt from abandon-on-leave.
		a.handleShutdown(ctx)
		return true
	}

	if tm, ok := a.graceTimers[userID]; ok {
		tm.Stop()
		delete(a.graceTimers, userID)
	}

	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok {
		a.mu.Unlock()
		return false
	}
	status := a.roomRec.Status
	if status == redisstore.RoomStatusPlaying && (seat.Status == redisstore.SeatConnected || seat.Status == redisstore.SeatReconnecting) {
		seat.Status = redisstore.SeatForfeited
		seat.TabCount = 0
		a.players[userID] = seat
	} else {
		delete(a.players, userID)
	}
	a.maybeMigrateHostLocked()
	remaining := len(a.players)
	a.mu.Unlock()

	if status == redisstore.RoomStatusPlaying && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now); err == nil {
			a.applyTransition(ctx, tr, now, nil)
		}
	}

	if remaining == 0 {
		a.handleShutdown(ctx)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return true
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
	return false
}

func (a *Actor) handleKick(ctx context.Context, targetID uuid.UUID, now time.Time) {
	if a.mode != game.ModeMultiplayer {
		return
	}
	expiresAt := now.Add(KickCooldown)
	if a.manager.roomStore != nil {
		if err := a.manager.roomStore.SetKick(ctx, a.code, targetID, expiresAt); err != nil {
			a.logWarn("SetKick failed", "err", err)
		}
	}

	if tm, ok := a.graceTimers[targetID]; ok {
		tm.Stop()
		delete(a.graceTimers, targetID)
	}

	a.mu.Lock()
	a.kicks[targetID] = expiresAt
	seat, ok := a.players[targetID]
	if ok {
		if a.roomRec.Status == redisstore.RoomStatusPlaying && (seat.Status == redisstore.SeatConnected || seat.Status == redisstore.SeatReconnecting) {
			seat.Status = redisstore.SeatForfeited
			seat.TabCount = 0
			a.players[targetID] = seat
		} else {
			delete(a.players, targetID)
		}
	}
	delete(a.roomRec.SessionScores, targetID)
	a.maybeMigrateHostLocked()
	a.mu.Unlock()

	if a.roomRec.Status == redisstore.RoomStatusPlaying && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, targetID, now); err == nil {
			a.applyTransition(ctx, tr, now, nil)
		}
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) handleUserDeleted(ctx context.Context, userID uuid.UUID, now time.Time) bool {
	if a.mode != game.ModeMultiplayer {
		if a.soloRec.UserID == userID {
			a.handleShutdown(ctx)
			if a.sessionID != nil && a.manager.soloStore != nil {
				_ = a.manager.soloStore.Delete(ctx, *a.sessionID)
			}
			return true
		}
		return false
	}

	if tm, ok := a.graceTimers[userID]; ok {
		tm.Stop()
		delete(a.graceTimers, userID)
	}

	a.mu.Lock()
	delete(a.players, userID)
	delete(a.profiles, userID)
	delete(a.kicks, userID)
	delete(a.roomRec.SessionScores, userID)
	a.maybeMigrateHostLocked()
	remaining := len(a.players)
	a.mu.Unlock()

	if a.roomRec.Status == redisstore.RoomStatusPlaying && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now); err == nil {
			a.applyTransition(ctx, tr, now, nil)
		}
	}

	if remaining == 0 {
		a.handleShutdown(ctx)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return true
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
	return false
}

func (a *Actor) handleAction(ctx context.Context, cmd ActionCommand) {
	now := time.Now().UTC()
	a.resetIdleTimer()

	var err error
	switch cmd.Type {
	case msgLobbySelectGame:
		err = a.handleSelectGame(ctx, cmd.UserID, cmd.Payload)
	case msgLobbySetReady:
		err = a.handleSetReady(ctx, cmd.UserID, cmd.Payload)
	case msgLobbyStart:
		err = a.handleStart(ctx, cmd.UserID, now)
	case msgLobbyReturnToLobby:
		err = a.handleReturnToLobby(ctx, cmd.UserID)
	case msgLobbyKick:
		err = a.handleLobbyKick(ctx, cmd.UserID, cmd.Payload, now)
	case msgLobbyLeave:
		a.handleLeave(ctx, cmd.UserID, now)
	case msgGameAction:
		err = a.handleGameAction(ctx, cmd.UserID, cmd.Payload, now)
	default:
		err = apperr.New(apperr.CodeInvalidRequest, "unknown action type")
	}

	if cmd.ReplyCh != nil {
		cmd.ReplyCh <- err
	} else if err != nil {
		code := apperr.CodeInvalidRequest
		if ae, ok := apperr.As(err); ok {
			code = ae.Code
		}
		a.publishError(ctx, &cmd.UserID, code, err.Error())
	}
}

func (a *Actor) handleSelectGame(ctx context.Context, userID uuid.UUID, payload json.RawMessage) error {
	if a.mode != game.ModeMultiplayer {
		return apperr.New(apperr.CodeInvalidRoomState, "cannot change game in solo session")
	}
	var req struct {
		GameSlug string          `json:"game_slug"`
		Config   json.RawMessage `json:"config"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return apperr.New(apperr.CodeInvalidRequest, "invalid select_game payload")
	}
	plugin, ok := a.manager.registry.Get(req.GameSlug)
	if !ok {
		return apperr.New(apperr.CodeNotFound, "unknown game")
	}
	validatedCfg, err := plugin.ValidateConfig(req.Config)
	if err != nil {
		return apperr.New(apperr.CodeInvalidConfig, err.Error())
	}

	a.mu.Lock()
	if a.roomRec.HostID != userID {
		a.mu.Unlock()
		return apperr.New(apperr.CodeNotHost, "only host can select game")
	}
	if a.roomRec.Status != redisstore.RoomStatusLobby {
		a.mu.Unlock()
		return apperr.New(apperr.CodeInvalidRoomState, "room must be in lobby")
	}
	a.roomRec.SelectedGame = req.GameSlug
	a.roomRec.GameConfig = validatedCfg
	a.plugin = plugin
	a.mu.Unlock()

	if err := a.checkpointAndBump(ctx); err != nil {
		return apperr.Wrap(apperr.CodeRedisUnavailable, "failed to save game selection", err)
	}
	a.publishSnapshot(ctx, nil)
	return nil
}

func (a *Actor) handleSetReady(ctx context.Context, userID uuid.UUID, payload json.RawMessage) error {
	if a.mode != game.ModeMultiplayer {
		return apperr.New(apperr.CodeInvalidRoomState, "ready state not used in solo session")
	}
	var req struct {
		Ready bool `json:"ready"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return apperr.New(apperr.CodeInvalidRequest, "invalid set_ready payload")
	}

	a.mu.Lock()
	if a.roomRec.Status != redisstore.RoomStatusLobby {
		a.mu.Unlock()
		return apperr.New(apperr.CodeInvalidRoomState, "room must be in lobby")
	}
	seat, ok := a.players[userID]
	if !ok {
		a.mu.Unlock()
		return apperr.New(apperr.CodeForbidden, "player not in room")
	}
	seat.Ready = req.Ready
	a.players[userID] = seat
	a.mu.Unlock()

	if err := a.checkpointAndBump(ctx); err != nil {
		return apperr.Wrap(apperr.CodeRedisUnavailable, "failed to save ready state", err)
	}
	a.publishSnapshot(ctx, nil)
	return nil
}

func (a *Actor) handleStart(ctx context.Context, userID uuid.UUID, now time.Time) error {
	if a.mode == game.ModeDaily {
		return apperr.New(apperr.CodeInvalidRoomState, "daily matches cannot be restarted")
	}

	if a.mode == game.ModeSolo {
		a.mu.Lock()
		if a.soloRec.UserID != userID {
			a.mu.Unlock()
			return apperr.New(apperr.CodeForbidden, "not session owner")
		}
		if a.soloRec.Status != redisstore.RoomStatusPostMatch {
			a.mu.Unlock()
			return apperr.New(apperr.CodeInvalidRoomState, "solo session is already active")
		}
		plugin := a.plugin
		cfg := a.soloRec.Config
		seenIDs := append([]string(nil), a.soloRec.SeenIDs...)
		prof := a.profiles[userID]
		a.mu.Unlock()

		if plugin == nil {
			return apperr.New(apperr.CodeNotFound, "game plugin unavailable")
		}
		seed, err := game.RandomSeed()
		if err != nil {
			return err
		}
		matchID := uuid.New()
		tr, err := plugin.NewMatch(game.MatchInitContext{
			MatchID: matchID,
			Seed:    seed,
			Mode:    game.ModeSolo,
			Players: []game.MatchPlayer{{
				UserID:      userID,
				DisplayName: prof.DisplayName,
				AvatarColor: prof.AvatarColor,
			}},
			Config:  cfg,
			SeenIDs: seenIDs,
			Now:     now,
		})
		if err != nil {
			return err
		}

		a.mu.Lock()
		a.soloRec.Status = redisstore.RoomStatusPlaying
		a.soloRec.CurrentMatchID = &matchID
		a.soloRec.CurrentMatchSeed = seed
		a.soloRec.CurrentMatchStartedAt = &now
		a.soloRec.UpdatedAt = now
		a.mu.Unlock()

		a.applyTransition(ctx, tr, now, nil)
		return nil
	}

	// Multiplayer start.
	a.mu.Lock()
	if a.roomRec.HostID != userID {
		a.mu.Unlock()
		return apperr.New(apperr.CodeNotHost, "only host can start match")
	}
	if a.roomRec.Status != redisstore.RoomStatusLobby && a.roomRec.Status != redisstore.RoomStatusPostMatch {
		a.mu.Unlock()
		return apperr.New(apperr.CodeInvalidRoomState, "room cannot start match in current state")
	}
	plugin := a.plugin
	if plugin == nil && a.roomRec.SelectedGame != "" {
		plugin, _ = a.manager.registry.Get(a.roomRec.SelectedGame)
		a.plugin = plugin
	}
	if plugin == nil {
		a.mu.Unlock()
		return apperr.New(apperr.CodeNotFound, "no game selected")
	}
	activePlayers := a.sortedActivePlayersLocked()
	meta := plugin.Meta()
	if len(activePlayers) < meta.MinPlayers || len(activePlayers) > meta.MaxPlayers {
		a.mu.Unlock()
		return apperr.New(apperr.CodePlayerCountOutOfRange, "player count out of range for selected game")
	}
	cfg := a.roomRec.GameConfig
	a.mu.Unlock()

	seed, err := game.RandomSeed()
	if err != nil {
		return err
	}
	matchID := uuid.New()
	tr, err := plugin.NewMatch(game.MatchInitContext{
		MatchID: matchID,
		Seed:    seed,
		Mode:    game.ModeMultiplayer,
		Players: activePlayers,
		Config:  cfg,
		Now:     now,
	})
	if err != nil {
		return err
	}

	a.mu.Lock()
	a.roomRec.Status = redisstore.RoomStatusPlaying
	a.roomRec.CurrentMatchID = &matchID
	a.roomRec.CurrentMatchSeed = seed
	a.roomRec.CurrentMatchStartedAt = &now
	for id, seat := range a.players {
		if seat.Status == redisstore.SeatSpectating || seat.Status == redisstore.SeatForfeited {
			seat.Status = redisstore.SeatConnected
		}
		seat.Ready = false
		a.players[id] = seat
	}
	a.mu.Unlock()

	a.applyTransition(ctx, tr, now, nil)
	return nil
}

func (a *Actor) handleReturnToLobby(ctx context.Context, userID uuid.UUID) error {
	if a.mode != game.ModeMultiplayer {
		return apperr.New(apperr.CodeInvalidRoomState, "not a multiplayer room")
	}
	a.mu.Lock()
	if a.roomRec.HostID != userID {
		a.mu.Unlock()
		return apperr.New(apperr.CodeNotHost, "only host can return to lobby")
	}
	if a.roomRec.Status != redisstore.RoomStatusPostMatch {
		a.mu.Unlock()
		return apperr.New(apperr.CodeInvalidRoomState, "room must be in postmatch")
	}
	a.roomRec.Status = redisstore.RoomStatusLobby
	a.roomRec.CurrentMatchID = nil
	a.roomRec.CurrentMatchSeed = 0
	a.roomRec.CurrentMatchStartedAt = nil
	a.state = nil
	a.nextTickAt = nil
	for id, seat := range a.players {
		seat.Ready = false
		if seat.Status == redisstore.SeatForfeited || seat.Status == redisstore.SeatSpectating {
			seat.Status = redisstore.SeatConnected
		}
		a.players[id] = seat
	}
	a.mu.Unlock()

	if err := a.checkpointAndBump(ctx); err != nil {
		return apperr.Wrap(apperr.CodeRedisUnavailable, "failed to return to lobby", err)
	}
	a.publishSnapshot(ctx, nil)
	return nil
}

func (a *Actor) handleLobbyKick(ctx context.Context, actorID uuid.UUID, payload json.RawMessage, now time.Time) error {
	if a.mode != game.ModeMultiplayer {
		return apperr.New(apperr.CodeInvalidRoomState, "not a multiplayer room")
	}
	var req struct {
		TargetUserID uuid.UUID `json:"target_user_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil || req.TargetUserID == uuid.Nil {
		return apperr.New(apperr.CodeInvalidRequest, "invalid kick payload")
	}
	a.mu.RLock()
	hostID := a.roomRec.HostID
	a.mu.RUnlock()
	if hostID != actorID {
		return apperr.New(apperr.CodeNotHost, "only host can kick players")
	}
	if req.TargetUserID == actorID {
		return apperr.New(apperr.CodeCannotKickSelf, "cannot kick yourself")
	}
	a.handleKick(ctx, req.TargetUserID, now)
	return nil
}

func (a *Actor) handleGameAction(ctx context.Context, userID uuid.UUID, payload json.RawMessage, now time.Time) error {
	if a.currentStatus() != redisstore.RoomStatusPlaying || a.plugin == nil || a.state == nil {
		return apperr.New(apperr.CodeInvalidRoomState, "no active match")
	}
	if a.mode == game.ModeMultiplayer {
		a.mu.RLock()
		seat, ok := a.players[userID]
		a.mu.RUnlock()
		if !ok || (seat.Status != redisstore.SeatConnected && seat.Status != redisstore.SeatReconnecting) {
			return apperr.New(apperr.CodeForbidden, "spectators cannot submit game actions")
		}
	}
	var act game.Action
	if err := json.Unmarshal(payload, &act); err != nil {
		return apperr.New(apperr.CodeInvalidRequest, "invalid game action payload")
	}
	tr, err := a.plugin.HandleAction(a.state, userID, act, now)
	if err != nil {
		return err
	}
	a.applyTransition(ctx, tr, now, &userID)
	return nil
}

func (a *Actor) applyTransition(ctx context.Context, tr game.Transition, now time.Time, _ *uuid.UUID) {
	// SkipCheckpoint transitions never overwrite durable state, never increment seq,
	// never write Redis, and publish events with Ephemeral: true.
	if tr.SkipCheckpoint {
		for _, evt := range tr.Events {
			a.publishEvent(ctx, evt, true)
		}
		if tr.NextTickAt != nil {
			a.nextTickAt = tr.NextTickAt
		}
		return
	}

	if a.plugin == nil {
		return
	}

	var matchBytes []byte
	if tr.State != nil {
		b, err := a.plugin.MarshalState(tr.State)
		if err != nil {
			a.logWarn("MarshalState failed", "err", err)
			a.publishError(ctx, nil, apperr.CodeInternalError, "failed to serialize game state")
			return
		}
		matchBytes = b
	}

	// Build candidate record and checkpoint before committing in-memory state.
	if a.mode == game.ModeMultiplayer {
		a.mu.RLock()
		nextRec := a.roomRec
		nextRec.Seq++
		playersCopy := make(map[uuid.UUID]redisstore.PlayerSeat, len(a.players))
		for id, seat := range a.players {
			playersCopy[id] = seat
		}
		a.mu.RUnlock()

		if a.manager.roomStore != nil {
			if err := a.manager.roomStore.SaveCheckpoint(ctx, nextRec, playersCopy, matchBytes); err != nil {
				a.publishError(ctx, nil, apperr.CodeRedisUnavailable, "state persistence unavailable")
				return
			}
		}

		a.mu.Lock()
		a.roomRec = nextRec
		a.state = tr.State
		a.nextTickAt = tr.NextTickAt
		a.mu.Unlock()
	} else {
		a.mu.RLock()
		nextRec := a.soloRec
		nextRec.Seq++
		nextRec.UpdatedAt = now
		a.mu.RUnlock()

		if a.manager.soloStore != nil {
			if err := a.manager.soloStore.SaveCheckpoint(ctx, nextRec, matchBytes); err != nil {
				a.publishError(ctx, nil, apperr.CodeRedisUnavailable, "state persistence unavailable")
				return
			}
		}

		a.mu.Lock()
		a.soloRec = nextRec
		a.state = tr.State
		a.nextTickAt = tr.NextTickAt
		a.mu.Unlock()
	}

	for _, evt := range tr.Events {
		a.publishEvent(ctx, evt, false)
	}
	a.publishGameState(ctx)

	if tr.Finished {
		a.finishMatch(ctx, now)
	}
}

func (a *Actor) finishMatch(ctx context.Context, now time.Time) {
	if a.plugin == nil || a.state == nil {
		return
	}
	result, ok := a.plugin.MatchResult(a.state)
	if !ok || result == nil {
		return
	}

	a.mu.Lock()
	var (
		matchID   uuid.UUID
		gameSlug  string
		roomCode  *string
		seed      int64
		cfg       json.RawMessage
		startedAt time.Time
		playDate  string
	)
	if a.mode == game.ModeMultiplayer {
		if a.roomRec.CurrentMatchID != nil {
			matchID = *a.roomRec.CurrentMatchID
		} else {
			matchID = uuid.New()
		}
		gameSlug = a.roomRec.SelectedGame
		rc := a.code
		roomCode = &rc
		seed = a.roomRec.CurrentMatchSeed
		cfg = a.roomRec.GameConfig
		if a.roomRec.CurrentMatchStartedAt != nil {
			startedAt = *a.roomRec.CurrentMatchStartedAt
		} else {
			startedAt = now
		}
		activeCount := len(result.Players)
		if activeCount >= 2 {
			deltas := ComputeSessionDeltas(result.Players, activeCount)
			for uid, d := range deltas {
				a.roomRec.SessionScores[uid] += d
			}
		}
		a.roomRec.Status = redisstore.RoomStatusPostMatch
	} else {
		if a.soloRec.CurrentMatchID != nil {
			matchID = *a.soloRec.CurrentMatchID
		} else {
			matchID = a.soloRec.SessionID
		}
		gameSlug = a.soloRec.GameSlug
		seed = a.soloRec.CurrentMatchSeed
		cfg = a.soloRec.Config
		if a.soloRec.CurrentMatchStartedAt != nil {
			startedAt = *a.soloRec.CurrentMatchStartedAt
		} else {
			startedAt = now
		}
		playDate = a.soloRec.PlayDate
		if len(result.UsedIDs) > 0 {
			a.soloRec.SeenIDs = append(a.soloRec.SeenIDs, result.UsedIDs...)
		}
		a.soloRec.Status = redisstore.RoomStatusPostMatch
		a.soloRec.UpdatedAt = now
	}
	a.nextTickAt = nil
	a.mu.Unlock()

	var streaks map[uuid.UUID]int
	if a.manager.stats != nil {
		out, err := a.manager.stats.FinishMatch(ctx, stats.FinishMatchInput{
			MatchID:    matchID,
			GameSlug:   gameSlug,
			Mode:       a.mode,
			RoomCode:   roomCode,
			Seed:       seed,
			Config:     cfg,
			StartedAt:  startedAt,
			FinishedAt: now,
			PlayDate:   playDate,
			Result:     result,
		})
		if err != nil {
			a.logWarn("stats FinishMatch failed", "match_id", matchID, "err", err)
		} else {
			streaks = out.PersonalStreaks
		}
	}

	_ = a.checkpointAndBump(ctx)

	payload := map[string]any{
		"match_id":       matchID,
		"game_slug":      gameSlug,
		"mode":           a.mode,
		"result":         result,
		"session_scores": a.sessionScoresCopy(),
	}
	msgBytes, err := json.Marshal(serverEnvelope{
		Type:    msgMatchFinished,
		Payload: payload,
	})
	if err == nil && a.manager.pubsub != nil {
		_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
			Seq:             a.currentSeq(),
			PersonalStreaks: streaks,
			Message:         msgBytes,
		})
	}
}

func (a *Actor) checkpointCurrent(ctx context.Context) error {
	var matchBytes []byte
	if a.plugin != nil && a.state != nil {
		if b, err := a.plugin.MarshalState(a.state); err == nil {
			matchBytes = b
		}
	}
	if a.mode == game.ModeMultiplayer {
		if a.manager.roomStore == nil {
			return nil
		}
		a.mu.RLock()
		rec := a.roomRec
		players := make(map[uuid.UUID]redisstore.PlayerSeat, len(a.players))
		for id, seat := range a.players {
			players[id] = seat
		}
		a.mu.RUnlock()
		return a.manager.roomStore.SaveCheckpoint(ctx, rec, players, matchBytes)
	}
	if a.manager.soloStore == nil {
		return nil
	}
	a.mu.RLock()
	rec := a.soloRec
	a.mu.RUnlock()
	return a.manager.soloStore.SaveCheckpoint(ctx, rec, matchBytes)
}

func (a *Actor) checkpointAndBump(ctx context.Context) error {
	var matchBytes []byte
	if a.plugin != nil && a.state != nil {
		b, err := a.plugin.MarshalState(a.state)
		if err != nil {
			return err
		}
		matchBytes = b
	}

	if a.mode == game.ModeMultiplayer {
		a.mu.RLock()
		nextRec := a.roomRec
		nextRec.Seq++
		players := make(map[uuid.UUID]redisstore.PlayerSeat, len(a.players))
		for id, seat := range a.players {
			players[id] = seat
		}
		a.mu.RUnlock()

		if a.manager.roomStore != nil {
			if err := a.manager.roomStore.SaveCheckpoint(ctx, nextRec, players, matchBytes); err != nil {
				return err
			}
		}
		a.mu.Lock()
		a.roomRec = nextRec
		a.mu.Unlock()
		return nil
	}

	a.mu.RLock()
	nextRec := a.soloRec
	nextRec.Seq++
	a.mu.RUnlock()

	if a.manager.soloStore != nil {
		if err := a.manager.soloStore.SaveCheckpoint(ctx, nextRec, matchBytes); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.soloRec = nextRec
	a.mu.Unlock()
	return nil
}

func (a *Actor) maybeMigrateHostLocked() {
	if a.mode != game.ModeMultiplayer {
		return
	}
	cur, ok := a.players[a.roomRec.HostID]
	if ok && (cur.Status == redisstore.SeatConnected || cur.Status == redisstore.SeatReconnecting) {
		if cur.Status == redisstore.SeatConnected {
			return
		}
	}

	pick := func(allowed func(redisstore.PlayerSeat) bool) (uuid.UUID, bool) {
		var best uuid.UUID
		var bestSeq uint64
		found := false
		for id, seat := range a.players {
			if !allowed(seat) {
				continue
			}
			if !found || seat.JoinSeq < bestSeq {
				best = id
				bestSeq = seat.JoinSeq
				found = true
			}
		}
		return best, found
	}

	// Prefer connected active players (lowest JoinSeq), then reconnecting active players.
	if next, ok := pick(func(s redisstore.PlayerSeat) bool { return s.Status == redisstore.SeatConnected }); ok {
		a.roomRec.HostID = next
		return
	}
	if next, ok := pick(func(s redisstore.PlayerSeat) bool { return s.Status == redisstore.SeatReconnecting }); ok {
		a.roomRec.HostID = next
		return
	}
	if a.roomRec.Status == redisstore.RoomStatusPlaying {
		if next, ok := pick(func(s redisstore.PlayerSeat) bool {
			return (s.Status == redisstore.SeatSpectating || s.Status == redisstore.SeatForfeited) && s.TabCount > 0
		}); ok {
			a.roomRec.HostID = next
			return
		}
		if next, ok := pick(func(s redisstore.PlayerSeat) bool {
			return s.Status == redisstore.SeatSpectating || s.Status == redisstore.SeatForfeited
		}); ok {
			a.roomRec.HostID = next
		}
	}
}

func (a *Actor) allPlayersDisconnectedLocked() bool {
	if len(a.players) == 0 {
		return true
	}
	for _, seat := range a.players {
		if seat.TabCount > 0 {
			return false
		}
	}
	return true
}

func (a *Actor) sortedActivePlayersLocked() []game.MatchPlayer {
	type pair struct {
		seat redisstore.PlayerSeat
		prof playerProfile
	}
	var list []pair
	for id, seat := range a.players {
		if seat.Status == redisstore.SeatForfeited || seat.Status == redisstore.SeatSpectating {
			continue
		}
		list = append(list, pair{seat: seat, prof: a.profiles[id]})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].seat.JoinSeq < list[j].seat.JoinSeq
	})
	out := make([]game.MatchPlayer, 0, len(list))
	for _, item := range list {
		out = append(out, game.MatchPlayer{
			UserID:      item.seat.UserID,
			DisplayName: item.prof.DisplayName,
			AvatarColor: item.prof.AvatarColor,
		})
	}
	return out
}

func (a *Actor) SnapshotFor(viewerID uuid.UUID) (*RoomSnapshot, string) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	nowMs := time.Now().UTC().UnixMilli()
	var gameState json.RawMessage
	if a.plugin != nil && a.state != nil {
		if view, err := a.plugin.ViewForPlayer(a.state, viewerID); err == nil {
			gameState = view
		}
	}

	if a.mode != game.ModeMultiplayer {
		sid := a.soloRec.SessionID
		prof := a.profiles[a.soloRec.UserID]
		return &RoomSnapshot{
			SessionID:    &sid,
			Mode:         a.mode,
			Status:       a.soloRec.Status,
			HostID:       a.soloRec.UserID,
			SelectedGame: a.soloRec.GameSlug,
			GameConfig:   a.soloRec.Config,
			Players: []PlayerSnapshot{{
				UserID:      a.soloRec.UserID,
				Username:    prof.Username,
				DisplayName: prof.DisplayName,
				AvatarColor: prof.AvatarColor,
				Status:      redisstore.SeatConnected,
				Ready:       true,
				JoinSeq:     1,
				IsHost:      true,
			}},
			SessionScores: map[uuid.UUID]int{},
			Seq:           a.soloRec.Seq,
			GameState:     gameState,
			ServerNowMs:   nowMs,
		}, a.channel
	}

	players := make([]PlayerSnapshot, 0, len(a.players))
	for id, seat := range a.players {
		prof := a.profiles[id]
		players = append(players, PlayerSnapshot{
			UserID:      id,
			Username:    prof.Username,
			DisplayName: prof.DisplayName,
			AvatarColor: prof.AvatarColor,
			Status:      seat.Status,
			Ready:       seat.Ready,
			JoinSeq:     seat.JoinSeq,
			IsHost:      id == a.roomRec.HostID,
		})
	}
	sort.Slice(players, func(i, j int) bool {
		return players[i].JoinSeq < players[j].JoinSeq
	})

	scores := make(map[uuid.UUID]int, len(a.roomRec.SessionScores))
	for id, score := range a.roomRec.SessionScores {
		scores[id] = score
	}

	return &RoomSnapshot{
		Code:          a.code,
		Mode:          game.ModeMultiplayer,
		Status:        a.roomRec.Status,
		HostID:        a.roomRec.HostID,
		SelectedGame:  a.roomRec.SelectedGame,
		GameConfig:    a.roomRec.GameConfig,
		Players:       players,
		SessionScores: scores,
		Seq:           a.roomRec.Seq,
		GameState:     gameState,
		ServerNowMs:   nowMs,
	}, a.channel
}

func (a *Actor) publishSnapshot(ctx context.Context, targetUserID *uuid.UUID) {
	if a.manager.pubsub == nil {
		return
	}
	var viewer uuid.UUID
	if targetUserID != nil {
		viewer = *targetUserID
	}
	snap, channel := a.SnapshotFor(viewer)
	msgBytes, err := json.Marshal(serverEnvelope{
		Type:    msgRoomSnapshot,
		Payload: snap,
	})
	if err != nil {
		return
	}
	_ = a.manager.pubsub.PublishEnvelope(ctx, channel, redisstore.Envelope{
		Seq:          snap.Seq,
		TargetUserID: targetUserID,
		Message:      msgBytes,
	})
}

func (a *Actor) publishGameState(ctx context.Context) {
	if a.manager.pubsub == nil || a.plugin == nil || a.state == nil {
		return
	}
	a.mu.RLock()
	targets := make([]uuid.UUID, 0, len(a.players)+1)
	if a.mode != game.ModeMultiplayer {
		targets = append(targets, a.soloRec.UserID)
	} else {
		for id := range a.players {
			targets = append(targets, id)
		}
	}
	seq := a.currentSeqLocked()
	a.mu.RUnlock()

	for _, uid := range targets {
		view, err := a.plugin.ViewForPlayer(a.state, uid)
		if err != nil {
			continue
		}
		msgBytes, err := json.Marshal(serverEnvelope{
			Type:    msgGameState,
			Payload: view,
		})
		if err != nil {
			continue
		}
		u := uid
		_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
			Seq:          seq,
			TargetUserID: &u,
			Message:      msgBytes,
		})
	}
}

func (a *Actor) publishEvent(ctx context.Context, evt game.RoomEvent, ephemeral bool) {
	if a.manager.pubsub == nil {
		return
	}
	msgBytes, err := json.Marshal(serverEnvelope{
		Type:    msgGameEvent,
		Payload: evt,
	})
	if err != nil {
		return
	}
	_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
		Seq:          a.currentSeq(),
		Ephemeral:    ephemeral,
		TargetUserID: evt.TargetUserID,
		Message:      msgBytes,
	})
}

func (a *Actor) publishError(ctx context.Context, targetUserID *uuid.UUID, code apperr.Code, message string) {
	if a.manager.pubsub == nil {
		return
	}
	msgBytes, err := json.Marshal(serverEnvelope{
		Type: msgError,
		Payload: map[string]string{
			"code":    string(code),
			"message": message,
		},
	})
	if err != nil {
		return
	}
	_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
		Seq:          a.currentSeq(),
		Ephemeral:    true,
		TargetUserID: targetUserID,
		Message:      msgBytes,
	})
}

func (a *Actor) currentSeq() uint64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.currentSeqLocked()
}

func (a *Actor) currentSeqLocked() uint64 {
	if a.mode == game.ModeMultiplayer {
		return a.roomRec.Seq
	}
	return a.soloRec.Seq
}

func (a *Actor) sessionScoresCopy() map[uuid.UUID]int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.mode != game.ModeMultiplayer {
		return map[uuid.UUID]int{}
	}
	cp := make(map[uuid.UUID]int, len(a.roomRec.SessionScores))
	for id, s := range a.roomRec.SessionScores {
		cp[id] = s
	}
	return cp
}

func (a *Actor) Channel() string {
	return a.channel
}

func (a *Actor) logWarn(msg string, args ...any) {
	if a.logger != nil {
		a.logger.Warn(msg, args...)
	}
}

var _ = errors.Is
