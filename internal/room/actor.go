package room

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/auth"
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

	nextTickAt          *time.Time
	graceTimers         map[uuid.UUID]*time.Timer
	graceTimerSeqs      map[uuid.UUID]uint64
	allDiscTimer        *time.Timer
	idleTimer           *time.Timer
	pendingFinish       bool
	pendingHostGrace    bool
	needsRecoveryTimers bool
	closed              bool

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
	Type        string `json:"type"`
	Payload     any    `json:"payload"`
	Seq         uint64 `json:"seq,omitempty"`
	ServerNowMs int64  `json:"server_now_ms,omitempty"`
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
		graceTimers:    make(map[uuid.UUID]*time.Timer),
		graceTimerSeqs: make(map[uuid.UUID]uint64),
		actionCh:       make(chan ActionCommand, ActionQueueCap),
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
		graceTimers:    make(map[uuid.UUID]*time.Timer),
		graceTimerSeqs: make(map[uuid.UUID]uint64),
		actionCh:       make(chan ActionCommand, ActionQueueCap),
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
	if len(a.controlQueue) == 0 {
		a.controlQueue = nil
	}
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
	if a.pendingFinish {
		a.pendingFinish = false
		a.finishMatch(ctx, time.Now().UTC())
	} else if a.plugin != nil && a.state != nil {
		a.nextTickAt = a.plugin.NextTickAt(a.state)
	}
	if a.needsRecoveryTimers {
		a.needsRecoveryTimers = false
		a.startRecoveryTimers(time.Now().UTC())
	}
	if a.pendingHostGrace {
		a.pendingHostGrace = false
		a.startInitialHostGrace()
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
			a.handleShutdown(context.Background(), true)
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
			if a.handleAction(ctx, cmd) {
				return
			}
		}
	}
}

func (a *Actor) startInitialHostGrace() {
	if a.mode != game.ModeMultiplayer || a.manager.reconnectGrace <= 0 {
		return
	}
	a.mu.RLock()
	hostID := a.roomRec.HostID
	seat, ok := a.players[hostID]
	a.mu.RUnlock()
	if !ok || seat.TabCount > 0 {
		return
	}
	// Schedule expiry without flickering the newly created host seat to "reconnecting".
	a.scheduleGraceTimer(hostID, a.manager.reconnectGrace)
}

func (a *Actor) startRecoveryTimers(now time.Time) {
	if a.mode != game.ModeMultiplayer || a.manager.reconnectGrace <= 0 {
		return
	}
	a.mu.RLock()
	type reconn struct {
		uid  uuid.UUID
		wait time.Duration
	}
	var list []reconn
	for uid, seat := range a.players {
		if seat.Status == redisstore.SeatReconnecting && seat.TabCount == 0 {
			wait := a.manager.reconnectGrace
			if seat.DisconnectedAt != nil {
				rem := a.manager.reconnectGrace - now.Sub(*seat.DisconnectedAt)
				if rem < 0 {
					rem = 0
				}
				wait = rem
			}
			list = append(list, reconn{uid: uid, wait: wait})
		}
	}
	playing := a.roomRec.Status == redisstore.RoomStatusPlaying
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.RUnlock()

	for _, r := range list {
		a.scheduleGraceTimer(r.uid, r.wait)
	}
	if playing && allDisc && a.allDiscTimer == nil {
		a.allDiscTimer = time.AfterFunc(a.manager.reconnectGrace, func() {
			a.EnqueueControl(ControlCommand{
				Kind: CtrlAbandonAllDisconnected,
				At:   time.Now().UTC(),
			})
		})
	}
}

func (a *Actor) scheduleGraceTimer(userID uuid.UUID, wait time.Duration) {
	if old, exists := a.graceTimers[userID]; exists {
		old.Stop()
	}
	a.graceTimerSeqs[userID]++
	seq := a.graceTimerSeqs[userID]
	uid := userID
	a.graceTimers[userID] = time.AfterFunc(wait, func() {
		a.EnqueueControl(ControlCommand{
			Kind:     CtrlGraceExpired,
			UserID:   uid,
			TimerSeq: seq,
			At:       time.Now().UTC(),
		})
	})
}

func (a *Actor) cancelGraceTimer(userID uuid.UUID) {
	if tm, ok := a.graceTimers[userID]; ok {
		tm.Stop()
		delete(a.graceTimers, userID)
	}
	a.graceTimerSeqs[userID]++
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
	case CtrlJoin:
		res := a.handleJoin(ctx, cmd.User, now)
		if cmd.JoinCh != nil {
			cmd.JoinCh <- res
		}
	case CtrlRollbackJoin:
		a.handleRollbackJoin(ctx, cmd.UserID, now)
	case CtrlSnapshot:
		snap, ch := a.snapshotForLocked(cmd.UserID)
		if cmd.SnapCh != nil {
			cmd.SnapCh <- snapshotResult{snap: snap, channel: ch}
		}
	case CtrlUserConnected:
		a.handleUserConnected(ctx, cmd.UserID, now)
	case CtrlUserDisconnected:
		a.handleUserDisconnected(ctx, cmd.UserID, now)
	case CtrlGraceExpired:
		a.handleGraceExpired(ctx, cmd.UserID, cmd.TimerSeq, now)
	case CtrlAbandonAllDisconnected:
		a.handleAbandonAllDisconnected(ctx, now)
	case CtrlLeave:
		return a.handleLeave(ctx, cmd.UserID, now)
	case CtrlKick:
		a.handleKick(ctx, cmd.UserID, now)
	case CtrlUserDeleted:
		return a.handleUserDeleted(ctx, cmd.UserID, now)
	case CtrlShutdown:
		a.handleShutdown(ctx, true)
		return true
	}
	return false
}

func (a *Actor) handleShutdown(ctx context.Context, checkpoint bool) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	hostID := a.roomRec.HostID
	soloUserID := a.soloRec.UserID
	a.mu.Unlock()

	if checkpoint {
		_ = a.checkpointCurrent(ctx)
	}
	if a.mode == game.ModeMultiplayer {
		a.manager.unregisterRoom(a.code, hostID)
	} else if a.sessionID != nil {
		a.manager.unregisterSolo(*a.sessionID, soloUserID)
	}
}

func (a *Actor) handleJoin(ctx context.Context, user auth.User, now time.Time) joinResult {
	a.resetIdleTimer()
	if a.mode != game.ModeMultiplayer {
		a.mu.Lock()
		if a.soloRec.UserID != user.ID {
			a.mu.Unlock()
			return joinResult{err: apperr.New(apperr.CodeForbidden, "not session owner")}
		}
		a.profiles[user.ID] = playerProfile{
			UserID:      user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			AvatarColor: user.AvatarColor,
		}
		a.mu.Unlock()
		snap, ch := a.snapshotForLocked(user.ID)
		return joinResult{snap: snap, channel: ch}
	}

	a.mu.Lock()
	for id, exp := range a.kicks {
		if !exp.After(now) {
			delete(a.kicks, id)
		}
	}
	if exp, kicked := a.kicks[user.ID]; kicked && exp.After(now) {
		a.mu.Unlock()
		return joinResult{err: apperr.New(apperr.CodeKickedCooldown, "you were recently kicked from this room")}
	}
	_, exists := a.players[user.ID]
	if !exists && len(a.players) >= MaxRoomOccupancy {
		a.mu.Unlock()
		return joinResult{err: apperr.New(apperr.CodeRoomFull, "room is full")}
	}
	prevProf, hadProf := a.profiles[user.ID]
	a.profiles[user.ID] = playerProfile{
		UserID:      user.ID,
		Username:    user.Username,
		DisplayName: user.DisplayName,
		AvatarColor: user.AvatarColor,
	}
	prevNextJoinSeq := a.roomRec.NextJoinSeq
	newlyAdded := false
	if !exists {
		newlyAdded = true
		status := redisstore.SeatConnected
		if a.roomRec.Status == redisstore.RoomStatusPlaying {
			status = redisstore.SeatSpectating
		}
		a.players[user.ID] = redisstore.PlayerSeat{
			UserID:  user.ID,
			Status:  status,
			JoinSeq: a.roomRec.NextJoinSeq,
		}
		a.roomRec.NextJoinSeq++
	}
	a.mu.Unlock()

	if err := a.checkpointAndBump(ctx); err != nil {
		a.mu.Lock()
		if newlyAdded {
			delete(a.players, user.ID)
			a.roomRec.NextJoinSeq = prevNextJoinSeq
		}
		if hadProf {
			a.profiles[user.ID] = prevProf
		} else {
			delete(a.profiles, user.ID)
		}
		a.mu.Unlock()
		return joinResult{err: apperr.Wrap(apperr.CodeRedisUnavailable, "failed to save join state", err)}
	}

	if newlyAdded {
		a.publishSnapshot(ctx, nil)
	}
	snap, ch := a.snapshotForLocked(user.ID)
	return joinResult{snap: snap, channel: ch, newlyAdded: newlyAdded}
}

func (a *Actor) handleRollbackJoin(ctx context.Context, userID uuid.UUID, _ time.Time) {
	if a.mode != game.ModeMultiplayer {
		return
	}
	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok || seat.TabCount > 0 {
		a.mu.Unlock()
		return
	}
	delete(a.players, userID)
	delete(a.profiles, userID)
	oldHost := a.roomRec.HostID
	newHost := a.maybeMigrateHostLocked()
	remaining := len(a.players)
	a.mu.Unlock()
	if newHost != oldHost {
		a.manager.transferHost(a.code, oldHost, newHost)
	}
	if remaining == 0 {
		a.handleShutdown(ctx, false)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return
	}
	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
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
	_ = a.applyTransition(ctx, tr, now, nil)
}

func (a *Actor) handleUserConnected(ctx context.Context, userID uuid.UUID, now time.Time) {
	a.resetIdleTimer()

	if a.mode != game.ModeMultiplayer {
		a.mu.RLock()
		owner := a.soloRec.UserID
		status := a.soloRec.Status
		a.mu.RUnlock()
		if owner != userID {
			return
		}
		if a.plugin != nil && a.state != nil && status == redisstore.RoomStatusPlaying {
			tr, err := a.plugin.OnPlayerReconnect(a.state, userID, now)
			if err == nil {
				_ = a.applyTransition(ctx, tr, now, &userID)
			}
		}
		return
	}

	// Cancel any pending reconnect grace and all-disconnected timers.
	a.cancelGraceTimer(userID)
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
	wasReconnecting := seat.Status == redisstore.SeatReconnecting
	if wasReconnecting {
		seat.Status = redisstore.SeatConnected
	}
	a.players[userID] = seat
	playing := a.roomRec.Status == redisstore.RoomStatusPlaying
	active := seat.Status == redisstore.SeatConnected
	a.mu.Unlock()

	if playing && active && wasReconnecting && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerReconnect(a.state, userID, now); err == nil {
			_ = a.applyTransition(ctx, tr, now, nil)
			a.publishSnapshot(ctx, nil)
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
	playing := a.roomRec.Status == redisstore.RoomStatusPlaying
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.Unlock()

	// Start per-user reconnect grace timer for multiplayer (do NOT forfeit or migrate host yet).
	if grace := a.manager.reconnectGrace; grace > 0 {
		a.scheduleGraceTimer(userID, grace)
	}

	// Start all-disconnected mid-match abandon timer for multiplayer.
	if playing && allDisc && a.allDiscTimer == nil && a.manager.reconnectGrace > 0 {
		a.allDiscTimer = time.AfterFunc(a.manager.reconnectGrace, func() {
			a.EnqueueControl(ControlCommand{
				Kind: CtrlAbandonAllDisconnected,
				At:   time.Now().UTC(),
			})
		})
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) handleAbandonAllDisconnected(ctx context.Context, now time.Time) {
	if a.mode != game.ModeMultiplayer {
		return
	}
	a.mu.RLock()
	playing := a.roomRec.Status == redisstore.RoomStatusPlaying
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.RUnlock()
	if !playing || !allDisc {
		return
	}
	a.abandonMultiplayerMatch(ctx, now)
}

func (a *Actor) handleGraceExpired(ctx context.Context, userID uuid.UUID, timerSeq uint64, now time.Time) {
	if a.mode != game.ModeMultiplayer {
		return
	}
	if timerSeq != 0 && a.graceTimerSeqs[userID] != timerSeq {
		return
	}

	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok || seat.TabCount > 0 || (seat.Status != redisstore.SeatReconnecting && seat.Status != redisstore.SeatConnected) {
		a.mu.Unlock()
		delete(a.graceTimers, userID)
		return
	}
	delete(a.graceTimers, userID)
	status := a.roomRec.Status
	if status == redisstore.RoomStatusPlaying {
		seat.Status = redisstore.SeatForfeited
		a.players[userID] = seat
	} else {
		delete(a.players, userID)
	}
	oldHost := a.roomRec.HostID
	newHost := a.maybeMigrateHostLocked()
	remaining := len(a.players)
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.Unlock()

	if newHost != oldHost {
		a.manager.transferHost(a.code, oldHost, newHost)
	}

	if status == redisstore.RoomStatusPlaying && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now); err == nil {
			_ = a.applyTransition(ctx, tr, now, nil)
		}
		if allDisc {
			// All multiplayer players disconnected past grace: abandon match cleanly.
			a.abandonMultiplayerMatch(ctx, now)
			return
		}
	} else if remaining == 0 {
		a.handleShutdown(ctx, false)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
}

func (a *Actor) abandonMultiplayerMatch(ctx context.Context, now time.Time) {
	a.mu.RLock()
	var matchID uuid.UUID
	if a.roomRec.CurrentMatchID != nil {
		matchID = *a.roomRec.CurrentMatchID
	}
	a.mu.RUnlock()

	if matchID != uuid.Nil && a.manager.stats != nil {
		if err := a.manager.stats.AbandonMatch(ctx, matchID, now); err != nil {
			a.logWarn("AbandonMatch failed", "match_id", matchID, "err", err)
		}
	}
	a.handleShutdown(ctx, false)
	if a.manager.roomStore != nil {
		_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
	}
}

func (a *Actor) handleLeave(ctx context.Context, userID uuid.UUID, now time.Time) bool {
	if a.mode == game.ModeSolo {
		if a.sessionID != nil && a.manager.soloStore != nil {
			_ = a.manager.soloStore.Delete(ctx, *a.sessionID)
		}
		a.handleShutdown(ctx, false)
		return true
	}
	if a.mode == game.ModeDaily {
		// Daily sessions remain alive in memory and checkpointed in Redis so they are resumable immediately.
		_ = a.checkpointCurrent(ctx)
		return false
	}

	a.cancelGraceTimer(userID)

	a.mu.Lock()
	seat, ok := a.players[userID]
	if !ok {
		a.mu.Unlock()
		return false
	}
	status := a.roomRec.Status
	wasActive := seat.Status == redisstore.SeatConnected || seat.Status == redisstore.SeatReconnecting
	if status == redisstore.RoomStatusPlaying && wasActive {
		seat.Status = redisstore.SeatForfeited
		seat.TabCount = 0
		a.players[userID] = seat
	} else {
		delete(a.players, userID)
	}
	oldHost := a.roomRec.HostID
	newHost := a.maybeMigrateHostLocked()
	remaining := len(a.players)
	a.mu.Unlock()

	if newHost != oldHost {
		a.manager.transferHost(a.code, oldHost, newHost)
	}

	if status == redisstore.RoomStatusPlaying && wasActive && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now); err == nil {
			_ = a.applyTransition(ctx, tr, now, nil)
		}
	}

	if remaining == 0 {
		a.handleShutdown(ctx, false)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return true
	}

	a.mu.RLock()
	curStatus := a.roomRec.Status
	hasActive := a.hasActiveNonForfeitedLocked()
	hasSpec := a.hasConnectedSpectatorLocked()
	allDisc := a.allPlayersDisconnectedLocked()
	a.mu.RUnlock()

	if curStatus == redisstore.RoomStatusPlaying {
		if !hasActive && !hasSpec {
			a.abandonMultiplayerMatch(ctx, now)
			return true
		}
		if allDisc && a.allDiscTimer == nil && a.manager.reconnectGrace > 0 {
			a.allDiscTimer = time.AfterFunc(a.manager.reconnectGrace, func() {
				a.EnqueueControl(ControlCommand{
					Kind: CtrlAbandonAllDisconnected,
					At:   time.Now().UTC(),
				})
			})
		}
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
	return false
}

func (a *Actor) handleKick(ctx context.Context, targetID uuid.UUID, now time.Time) error {
	if a.mode != game.ModeMultiplayer {
		return nil
	}
	expiresAt := now.Add(KickCooldown)
	if a.manager.roomStore != nil {
		if err := a.manager.roomStore.SetKick(ctx, a.code, targetID, expiresAt); err != nil {
			a.logWarn("SetKick failed", "err", err)
			return apperr.Wrap(apperr.CodeRedisUnavailable, "failed to record kick", err)
		}
	}

	a.cancelGraceTimer(targetID)

	a.mu.Lock()
	a.kicks[targetID] = expiresAt
	seat, ok := a.players[targetID]
	status := a.roomRec.Status
	wasActive := false
	if ok {
		wasActive = seat.Status == redisstore.SeatConnected || seat.Status == redisstore.SeatReconnecting
		if status == redisstore.RoomStatusPlaying && wasActive {
			seat.Status = redisstore.SeatForfeited
			seat.TabCount = 0
			a.players[targetID] = seat
		} else {
			delete(a.players, targetID)
		}
	}
	oldHost := a.roomRec.HostID
	newHost := a.maybeMigrateHostLocked()
	a.mu.Unlock()

	if newHost != oldHost {
		a.manager.transferHost(a.code, oldHost, newHost)
	}

	if status == redisstore.RoomStatusPlaying && wasActive && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, targetID, now); err == nil {
			_ = a.applyTransition(ctx, tr, now, nil)
		}
	}

	a.mu.RLock()
	curStatus := a.roomRec.Status
	hasActive := a.hasActiveNonForfeitedLocked()
	hasSpec := a.hasConnectedSpectatorLocked()
	remaining := len(a.players)
	a.mu.RUnlock()
	if remaining == 0 {
		a.handleShutdown(ctx, false)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return nil
	}
	if curStatus == redisstore.RoomStatusPlaying && !hasActive && !hasSpec {
		a.abandonMultiplayerMatch(ctx, now)
		return nil
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
	return nil
}

func (a *Actor) handleUserDeleted(ctx context.Context, userID uuid.UUID, now time.Time) bool {
	if a.mode != game.ModeMultiplayer {
		a.mu.RLock()
		owner := a.soloRec.UserID
		a.mu.RUnlock()
		if owner == userID {
			if a.sessionID != nil && a.manager.soloStore != nil {
				_ = a.manager.soloStore.Delete(ctx, *a.sessionID)
			}
			a.handleShutdown(ctx, false)
			return true
		}
		return false
	}

	a.mu.Lock()
	seat, hasSeat := a.players[userID]
	_, hasProf := a.profiles[userID]
	_, hasKick := a.kicks[userID]
	_, hasScore := a.roomRec.SessionScores[userID]
	if !hasSeat && !hasProf && !hasKick && !hasScore {
		a.mu.Unlock()
		return false
	}
	wasActive := hasSeat && (seat.Status == redisstore.SeatConnected || seat.Status == redisstore.SeatReconnecting)
	status := a.roomRec.Status
	delete(a.players, userID)
	delete(a.profiles, userID)
	delete(a.kicks, userID)
	delete(a.roomRec.SessionScores, userID)
	oldHost := a.roomRec.HostID
	newHost := a.maybeMigrateHostLocked()
	remaining := len(a.players)
	a.mu.Unlock()

	a.cancelGraceTimer(userID)
	if newHost != oldHost {
		a.manager.transferHost(a.code, oldHost, newHost)
	}

	if status == redisstore.RoomStatusPlaying && wasActive && a.plugin != nil && a.state != nil {
		if tr, err := a.plugin.OnPlayerDisconnect(a.state, userID, now); err == nil {
			_ = a.applyTransition(ctx, tr, now, nil)
		}
	}

	if remaining == 0 {
		a.handleShutdown(ctx, false)
		if a.manager.roomStore != nil {
			_ = a.manager.roomStore.DeleteRoom(ctx, a.code)
		}
		return true
	}

	a.mu.RLock()
	curStatus := a.roomRec.Status
	hasActive := a.hasActiveNonForfeitedLocked()
	hasSpec := a.hasConnectedSpectatorLocked()
	a.mu.RUnlock()
	if curStatus == redisstore.RoomStatusPlaying && !hasActive && !hasSpec {
		a.abandonMultiplayerMatch(ctx, now)
		return true
	}

	_ = a.checkpointAndBump(ctx)
	a.publishSnapshot(ctx, nil)
	return false
}

func (a *Actor) handleAction(ctx context.Context, cmd ActionCommand) bool {
	now := time.Now().UTC()
	a.resetIdleTimer()

	var err error
	var stop bool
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
		stop = a.handleLeave(ctx, cmd.UserID, now)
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
	return stop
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
	if a.roomRec.Status != redisstore.RoomStatusLobby && a.roomRec.Status != redisstore.RoomStatusPostMatch {
		a.mu.Unlock()
		return apperr.New(apperr.CodeInvalidRoomState, "room must be in lobby or postmatch")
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
	if a.roomRec.Status != redisstore.RoomStatusLobby && a.roomRec.Status != redisstore.RoomStatusPostMatch {
		a.mu.Unlock()
		return apperr.New(apperr.CodeInvalidRoomState, "room must be in lobby or postmatch")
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
		prevRec := a.soloRec
		a.soloRec.Status = redisstore.RoomStatusPlaying
		a.soloRec.CurrentMatchID = &matchID
		a.soloRec.CurrentMatchSeed = seed
		a.soloRec.CurrentMatchStartedAt = &now
		a.soloRec.UpdatedAt = now
		a.mu.Unlock()

		if err := a.applyTransitionWithSnapshot(ctx, tr, now, true); err != nil {
			a.mu.Lock()
			a.soloRec = prevRec
			a.mu.Unlock()
			return err
		}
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
	// Promote spectators/forfeited seats before counting active players when starting from postmatch.
	prevPlayers := make(map[uuid.UUID]redisstore.PlayerSeat, len(a.players))
	for id, seat := range a.players {
		prevPlayers[id] = seat
	}
	for id, seat := range a.players {
		if a.roomRec.Status == redisstore.RoomStatusPostMatch && (seat.Status == redisstore.SeatSpectating || seat.Status == redisstore.SeatForfeited) {
			seat.Status = redisstore.SeatConnected
			a.players[id] = seat
		}
	}
	activePlayers := a.sortedActivePlayersLocked()
	meta := plugin.Meta()
	if len(activePlayers) < meta.MinPlayers || len(activePlayers) > meta.MaxPlayers {
		a.players = prevPlayers
		a.mu.Unlock()
		return apperr.New(apperr.CodePlayerCountOutOfRange, "player count out of range for selected game")
	}
	if a.roomRec.Status == redisstore.RoomStatusLobby {
		for _, ap := range activePlayers {
			if ap.UserID == a.roomRec.HostID {
				continue
			}
			if seat, ok := a.players[ap.UserID]; ok && !seat.Ready {
				a.players = prevPlayers
				a.mu.Unlock()
				return apperr.New(apperr.CodeInvalidRoomState, "all players must be ready before starting")
			}
		}
	}
	cfg := a.roomRec.GameConfig
	prevRec := a.roomRec
	a.mu.Unlock()

	seed, err := game.RandomSeed()
	if err != nil {
		a.mu.Lock()
		a.players = prevPlayers
		a.mu.Unlock()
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
		a.mu.Lock()
		a.players = prevPlayers
		a.mu.Unlock()
		return err
	}

	a.mu.Lock()
	a.roomRec.Status = redisstore.RoomStatusPlaying
	a.roomRec.CurrentMatchID = &matchID
	a.roomRec.CurrentMatchSeed = seed
	a.roomRec.CurrentMatchStartedAt = &now
	for id, seat := range a.players {
		seat.Ready = false
		a.players[id] = seat
	}
	a.mu.Unlock()

	if err := a.applyTransitionWithSnapshot(ctx, tr, now, true); err != nil {
		a.mu.Lock()
		a.roomRec = prevRec
		a.players = prevPlayers
		a.mu.Unlock()
		return err
	}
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
		UserID uuid.UUID `json:"user_id"`
	}
	if err := json.Unmarshal(payload, &req); err != nil || req.UserID == uuid.Nil {
		return apperr.New(apperr.CodeInvalidRequest, "invalid kick payload")
	}
	a.mu.RLock()
	hostID := a.roomRec.HostID
	a.mu.RUnlock()
	if hostID != actorID {
		return apperr.New(apperr.CodeNotHost, "only host can kick players")
	}
	if req.UserID == actorID {
		return apperr.New(apperr.CodeCannotKickSelf, "cannot kick yourself")
	}
	return a.handleKick(ctx, req.UserID, now)
}

func (a *Actor) handleGameAction(ctx context.Context, userID uuid.UUID, payload json.RawMessage, now time.Time) error {
	if a.currentStatus() != redisstore.RoomStatusPlaying || a.plugin == nil || a.state == nil {
		return apperr.New(apperr.CodeInvalidRoomState, "no active match")
	}
	if a.mode == game.ModeMultiplayer {
		a.mu.RLock()
		seat, ok := a.players[userID]
		a.mu.RUnlock()
		if !ok || seat.Status != redisstore.SeatConnected {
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
	return a.applyTransition(ctx, tr, now, &userID)
}

func (a *Actor) applyTransition(ctx context.Context, tr game.Transition, now time.Time, _ *uuid.UUID) error {
	return a.applyTransitionWithSnapshot(ctx, tr, now, false)
}

func (a *Actor) applyTransitionWithSnapshot(ctx context.Context, tr game.Transition, now time.Time, emitSnapshot bool) error {
	// SkipCheckpoint transitions never overwrite durable state, never increment seq,
	// never write Redis, and publish events with Ephemeral: true.
	if tr.SkipCheckpoint {
		for _, evt := range tr.Events {
			a.publishEvent(ctx, evt, true)
		}
		if tr.NextTickAt != nil {
			a.nextTickAt = tr.NextTickAt
		}
		return nil
	}

	if a.plugin == nil {
		return nil
	}

	var matchBytes []byte
	if tr.State != nil {
		b, err := a.plugin.MarshalState(tr.State)
		if err != nil {
			a.logWarn("MarshalState failed", "err", err)
			err = apperr.New(apperr.CodeInternalError, "failed to serialize game state")
			a.publishError(ctx, nil, apperr.CodeInternalError, err.Error())
			return err
		}
		matchBytes = b
	}

	nextTick := tr.NextTickAt
	if nextTick == nil && tr.State != nil && !tr.Finished {
		nextTick = a.plugin.NextTickAt(tr.State)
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
				ae := apperr.Wrap(apperr.CodeRedisUnavailable, "state persistence unavailable", err)
				a.publishError(ctx, nil, apperr.CodeRedisUnavailable, ae.Message)
				return ae
			}
		}

		a.mu.Lock()
		a.roomRec = nextRec
		a.state = tr.State
		a.nextTickAt = nextTick
		a.mu.Unlock()
	} else {
		a.mu.RLock()
		nextRec := a.soloRec
		nextRec.Seq++
		nextRec.UpdatedAt = now
		a.mu.RUnlock()

		if a.manager.soloStore != nil {
			if err := a.manager.soloStore.SaveCheckpoint(ctx, nextRec, matchBytes); err != nil {
				ae := apperr.Wrap(apperr.CodeRedisUnavailable, "state persistence unavailable", err)
				a.publishError(ctx, nil, apperr.CodeRedisUnavailable, ae.Message)
				return ae
			}
		}

		a.mu.Lock()
		a.soloRec = nextRec
		a.state = tr.State
		a.nextTickAt = nextTick
		a.mu.Unlock()
	}

	if emitSnapshot {
		a.publishSnapshot(ctx, nil)
	}
	for _, evt := range tr.Events {
		a.publishEvent(ctx, evt, false)
	}
	a.publishGameState(ctx)

	if tr.Finished {
		a.finishMatch(ctx, now)
	}
	return nil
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
		deltas    map[uuid.UUID]int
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
			deltas = ComputeSessionDeltas(result.Players, activeCount)
			for uid, d := range deltas {
				if _, exists := a.players[uid]; exists {
					a.roomRec.SessionScores[uid] += d
				}
			}
		}
		a.roomRec.Status = redisstore.RoomStatusPostMatch
		for id, seat := range a.players {
			if seat.Status == redisstore.SeatSpectating {
				if seat.TabCount > 0 {
					seat.Status = redisstore.SeatConnected
				} else {
					seat.Status = redisstore.SeatReconnecting
				}
				seat.Ready = false
				a.players[id] = seat
			} else if seat.Status == redisstore.SeatForfeited {
				if seat.TabCount > 0 {
					seat.Status = redisstore.SeatConnected
					seat.Ready = false
					a.players[id] = seat
				} else {
					delete(a.players, id)
				}
			} else {
				seat.Ready = false
				a.players[id] = seat
			}
		}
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
			seen := make(map[string]struct{}, len(a.soloRec.SeenIDs))
			for _, id := range a.soloRec.SeenIDs {
				seen[id] = struct{}{}
			}
			for _, id := range result.UsedIDs {
				if _, dup := seen[id]; !dup {
					seen[id] = struct{}{}
					a.soloRec.SeenIDs = append(a.soloRec.SeenIDs, id)
				}
			}
		}
		a.soloRec.Status = redisstore.RoomStatusPostMatch
		a.soloRec.UpdatedAt = now
	}
	a.nextTickAt = nil
	a.mu.Unlock()

	if deltas == nil {
		deltas = map[uuid.UUID]int{}
	}

	var streaks map[uuid.UUID]int
	persisted := false
	if a.manager.stats != nil {
		in := stats.FinishMatchInput{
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
		}
		out, err := a.manager.stats.FinishMatch(ctx, in)
		if err != nil {
			// Single immediate retry for transient serialization/network errors.
			out, err = a.manager.stats.FinishMatch(ctx, in)
		}
		if err != nil {
			if a.logger != nil {
				a.logger.Error("stats FinishMatch failed", "match_id", matchID, "err", err)
			}
			a.publishError(ctx, nil, apperr.CodeInternalError, "failed to persist match stats")
		} else {
			streaks = out.PersonalStreaks
			persisted = out.Persisted
		}
	}

	if err := a.checkpointAndBump(ctx); err != nil {
		a.logWarn("postmatch checkpointAndBump failed", "match_id", matchID, "err", err)
	}

	payload := map[string]any{
		"match_id":             matchID,
		"game_slug":            gameSlug,
		"mode":                 a.mode,
		"result":               result,
		"session_scores":       a.sessionScoresCopy(),
		"session_scores_delta": deltas,
		"persisted":            persisted,
	}
	nowMs := time.Now().UTC().UnixMilli()
	seq := a.currentSeq()
	msgBytes, err := json.Marshal(serverEnvelope{
		Type:        msgMatchFinished,
		Payload:     payload,
		Seq:         seq,
		ServerNowMs: nowMs,
	})
	if err == nil && a.manager.pubsub != nil {
		_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
			Seq:             seq,
			PersonalStreaks: streaks,
			Message:         msgBytes,
		})
	}
	a.publishSnapshot(ctx, nil)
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

func (a *Actor) maybeMigrateHostLocked() uuid.UUID {
	oldHost := a.roomRec.HostID
	if a.mode != game.ModeMultiplayer {
		return oldHost
	}
	// Do not migrate host while they are connected or within reconnect grace.
	cur, ok := a.players[oldHost]
	if ok && (cur.Status == redisstore.SeatConnected || cur.Status == redisstore.SeatReconnecting) {
		return oldHost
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
		return next
	}
	if next, ok := pick(func(s redisstore.PlayerSeat) bool { return s.Status == redisstore.SeatReconnecting }); ok {
		a.roomRec.HostID = next
		return next
	}
	if a.roomRec.Status == redisstore.RoomStatusPlaying {
		if next, ok := pick(func(s redisstore.PlayerSeat) bool {
			return (s.Status == redisstore.SeatSpectating || s.Status == redisstore.SeatForfeited) && s.TabCount > 0
		}); ok {
			a.roomRec.HostID = next
			return next
		}
		if next, ok := pick(func(s redisstore.PlayerSeat) bool {
			return s.Status == redisstore.SeatSpectating || s.Status == redisstore.SeatForfeited
		}); ok {
			a.roomRec.HostID = next
			return next
		}
	}
	return a.roomRec.HostID
}

func (a *Actor) allPlayersDisconnectedLocked() bool {
	if len(a.players) == 0 {
		return true
	}
	for _, seat := range a.players {
		if seat.Status == redisstore.SeatSpectating || seat.Status == redisstore.SeatForfeited {
			continue
		}
		if seat.TabCount > 0 {
			return false
		}
	}
	return true
}

func (a *Actor) hasActiveNonForfeitedLocked() bool {
	for _, seat := range a.players {
		if seat.Status == redisstore.SeatConnected || seat.Status == redisstore.SeatReconnecting {
			return true
		}
	}
	return false
}

func (a *Actor) hasConnectedSpectatorLocked() bool {
	for _, seat := range a.players {
		if seat.Status == redisstore.SeatSpectating && seat.TabCount > 0 {
			return true
		}
	}
	return false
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

func (a *Actor) viewerIDForSeatLocked(viewerID uuid.UUID) uuid.UUID {
	if a.mode != game.ModeMultiplayer || viewerID == uuid.Nil {
		return viewerID
	}
	if a.roomRec.Status != redisstore.RoomStatusPlaying {
		return viewerID
	}
	seat, ok := a.players[viewerID]
	if !ok || seat.Status == redisstore.SeatSpectating || seat.Status == redisstore.SeatForfeited {
		return uuid.Nil
	}
	return viewerID
}

func (a *Actor) SnapshotFor(viewerID uuid.UUID) (*RoomSnapshot, string) {
	resCh := make(chan snapshotResult, 1)
	a.EnqueueControl(ControlCommand{
		Kind:   CtrlSnapshot,
		UserID: viewerID,
		SnapCh: resCh,
	})
	select {
	case res := <-resCh:
		return res.snap, res.channel
	case <-a.done:
		return a.snapshotForLocked(viewerID)
	}
}

func (a *Actor) snapshotForLocked(viewerID uuid.UUID) (*RoomSnapshot, string) {
	return a.buildSnapshotLocked(viewerID, true)
}

func (a *Actor) buildSnapshotLocked(viewerID uuid.UUID, includeGameState bool) (*RoomSnapshot, string) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	nowMs := time.Now().UTC().UnixMilli()
	effectiveViewer := a.viewerIDForSeatLocked(viewerID)
	var gameState json.RawMessage
	if includeGameState && a.plugin != nil && a.state != nil {
		if view, err := a.plugin.ViewForPlayer(a.state, effectiveViewer); err == nil {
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
	includeGameState := targetUserID != nil
	if targetUserID != nil {
		viewer = *targetUserID
	}
	// Broadcast snapshots must omit game_state so they never overwrite players'
	// personalized views with the uuid.Nil spectator view.
	snap, channel := a.buildSnapshotLocked(viewer, includeGameState)
	msgBytes, err := json.Marshal(serverEnvelope{
		Type:        msgRoomSnapshot,
		Payload:     snap,
		Seq:         snap.Seq,
		ServerNowMs: snap.ServerNowMs,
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
	type viewTarget struct {
		target uuid.UUID
		viewer uuid.UUID
	}
	targets := make([]viewTarget, 0, len(a.players)+1)
	if a.mode != game.ModeMultiplayer {
		targets = append(targets, viewTarget{target: a.soloRec.UserID, viewer: a.soloRec.UserID})
	} else {
		for id := range a.players {
			targets = append(targets, viewTarget{target: id, viewer: a.viewerIDForSeatLocked(id)})
		}
	}
	seq := a.currentSeqLocked()
	a.mu.RUnlock()

	nowMs := time.Now().UTC().UnixMilli()
	for _, vt := range targets {
		view, err := a.plugin.ViewForPlayer(a.state, vt.viewer)
		if err != nil {
			continue
		}
		msgBytes, err := json.Marshal(serverEnvelope{
			Type:        msgGameState,
			Payload:     view,
			Seq:         seq,
			ServerNowMs: nowMs,
		})
		if err != nil {
			continue
		}
		u := vt.target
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
	seq := a.currentSeq()
	msgBytes, err := json.Marshal(serverEnvelope{
		Type:        msgGameEvent,
		Payload:     evt,
		Seq:         seq,
		ServerNowMs: time.Now().UTC().UnixMilli(),
	})
	if err != nil {
		return
	}
	_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
		Seq:          seq,
		Ephemeral:    ephemeral,
		TargetUserID: evt.TargetUserID,
		Message:      msgBytes,
	})
}

func (a *Actor) publishError(ctx context.Context, targetUserID *uuid.UUID, code apperr.Code, message string) {
	if a.manager.pubsub == nil {
		return
	}
	seq := a.currentSeq()
	msgBytes, err := json.Marshal(serverEnvelope{
		Type: msgError,
		Payload: map[string]string{
			"code":    string(code),
			"message": message,
		},
		Seq:         seq,
		ServerNowMs: time.Now().UTC().UnixMilli(),
	})
	if err != nil {
		return
	}
	_ = a.manager.pubsub.PublishEnvelope(ctx, a.channel, redisstore.Envelope{
		Seq:          seq,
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

func (a *Actor) OwnerID() uuid.UUID {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.mode != game.ModeMultiplayer {
		return a.soloRec.UserID
	}
	return a.roomRec.HostID
}

func (a *Actor) logWarn(msg string, args ...any) {
	if a.logger != nil {
		a.logger.Warn(msg, args...)
	}
}
