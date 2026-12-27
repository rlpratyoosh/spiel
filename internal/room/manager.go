package room

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/redisstore"
)

func NewManager(deps ManagerDeps) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		rooms:          make(map[string]*Actor),
		solos:          make(map[uuid.UUID]*Actor),
		hostedByUser:   make(map[uuid.UUID]map[string]struct{}),
		solosByUser:    make(map[uuid.UUID]map[uuid.UUID]struct{}),
		registry:       deps.Registry,
		roomStore:      deps.RoomStore,
		soloStore:      deps.SoloStore,
		pubsub:         deps.PubSub,
		stats:          deps.Stats,
		lookupUsers:    deps.LookupUsers,
		dailySalt:      deps.DailySalt,
		reconnectGrace: deps.ReconnectGrace,
		roomIdleTTL:    deps.RoomIdleTTL,
		logger:         deps.Logger,
		baseCtx:        ctx,
		baseCancel:     cancel,
	}
}

func (m *Manager) CreateRoom(ctx context.Context, host auth.User) (string, error) {
	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		return "", apperr.New(apperr.CodeInvalidRoomState, "server shutting down")
	}
	if len(m.hostedByUser[host.ID]) >= MaxHostedRooms {
		m.mu.Unlock()
		return "", apperr.New(apperr.CodeTooManyRooms, "maximum hosted rooms reached")
	}
	m.mu.Unlock()

	now := time.Now().UTC()
	var code string
	var rec redisstore.RoomRecord
	for attempt := 0; attempt < maxCodeRetries; attempt++ {
		candidate, err := GenerateCode()
		if err != nil {
			return "", err
		}
		rec = redisstore.RoomRecord{
			Code:          candidate,
			HostID:        host.ID,
			Status:        redisstore.RoomStatusLobby,
			GameConfig:    json.RawMessage(`{}`),
			SessionScores: map[uuid.UUID]int{},
			NextJoinSeq:   1,
			Seq:           1,
			CreatedAt:     now,
		}
		if m.roomStore == nil {
			m.mu.RLock()
			_, exists := m.rooms[candidate]
			m.mu.RUnlock()
			if exists {
				continue
			}
			code = candidate
			break
		}
		created, err := m.roomStore.TryCreateRoom(ctx, rec)
		if err != nil {
			return "", apperr.Wrap(apperr.CodeRedisUnavailable, "failed to create room", err)
		}
		if created {
			code = candidate
			break
		}
	}
	if code == "" {
		return "", apperr.New(apperr.CodeRedisUnavailable, "failed to allocate unique room code")
	}

	seat := redisstore.PlayerSeat{
		UserID:  host.ID,
		Status:  redisstore.SeatConnected,
		JoinSeq: 1,
	}
	players := map[uuid.UUID]redisstore.PlayerSeat{host.ID: seat}
	rec.NextJoinSeq = 2

	if m.roomStore != nil {
		if err := m.roomStore.SaveCheckpoint(ctx, rec, players, nil); err != nil {
			_ = m.roomStore.DeleteRoom(ctx, code)
			return "", apperr.Wrap(apperr.CodeRedisUnavailable, "failed to initialize room", err)
		}
	}

	actor := newRoomActor(m, rec, players, nil, nil, nil)
	actor.pendingHostGrace = true
	actor.profiles[host.ID] = playerProfile{
		UserID:      host.ID,
		Username:    host.Username,
		DisplayName: host.DisplayName,
		AvatarColor: host.AvatarColor,
	}

	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		if m.roomStore != nil {
			_ = m.roomStore.DeleteRoom(ctx, code)
		}
		return "", apperr.New(apperr.CodeInvalidRoomState, "server shutting down")
	}
	if len(m.hostedByUser[host.ID]) >= MaxHostedRooms {
		m.mu.Unlock()
		if m.roomStore != nil {
			_ = m.roomStore.DeleteRoom(ctx, code)
		}
		return "", apperr.New(apperr.CodeTooManyRooms, "maximum hosted rooms reached")
	}
	m.rooms[code] = actor
	m.trackHostedLocked(host.ID, code)
	actor.start(m.baseCtx)
	m.mu.Unlock()

	return code, nil
}

func (m *Manager) GetRoomPreview(ctx context.Context, code string) (*RoomPreview, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	actor, ok := m.GetRoomActor(normalized)
	if !ok {
		return nil, apperr.New(apperr.CodeRoomNotFound, "room not found")
	}
	actor.mu.RLock()
	defer actor.mu.RUnlock()

	hostName := ""
	if prof, exists := actor.profiles[actor.roomRec.HostID]; exists {
		hostName = prof.DisplayName
	}
	return &RoomPreview{
		Code:         normalized,
		Status:       actor.roomRec.Status,
		SelectedGame: actor.roomRec.SelectedGame,
		PlayerCount:  len(actor.players),
		MaxOccupancy: MaxRoomOccupancy,
		HostName:     hostName,
	}, nil
}

func (m *Manager) JoinRoom(ctx context.Context, code string, user auth.User) (*RoomSnapshot, string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	actor, ok := m.GetRoomActor(normalized)
	if !ok {
		return nil, "", apperr.New(apperr.CodeRoomNotFound, "room not found")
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
		return nil, "", apperr.New(apperr.CodeRoomNotFound, "room closed")
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

func (m *Manager) RollbackJoin(code string, userID uuid.UUID) {
	actor, ok := m.GetRoomActor(code)
	if !ok {
		return
	}
	actor.EnqueueControl(ControlCommand{
		Kind:   CtrlRollbackJoin,
		UserID: userID,
		At:     time.Now().UTC(),
	})
}

func (m *Manager) GetRoomActor(code string) (*Actor, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.rooms[normalized]
	return a, ok
}

func (m *Manager) HandleUserDeleted(ctx context.Context, userID uuid.UUID) {
	m.mu.RLock()
	var targets []*Actor
	for _, a := range m.rooms {
		targets = append(targets, a)
	}
	for _, a := range m.solos {
		targets = append(targets, a)
	}
	m.mu.RUnlock()

	now := time.Now().UTC()
	for _, a := range targets {
		a.EnqueueControl(ControlCommand{
			Kind:   CtrlUserDeleted,
			UserID: userID,
			At:     now,
		})
	}
}

func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		return nil
	}
	m.shuttingDown = true
	actors := make([]*Actor, 0, len(m.rooms)+len(m.solos))
	for _, a := range m.rooms {
		actors = append(actors, a)
	}
	for _, a := range m.solos {
		actors = append(actors, a)
	}
	m.mu.Unlock()

	now := time.Now().UTC()
	for _, a := range actors {
		a.EnqueueControl(ControlCommand{
			Kind: CtrlShutdown,
			At:   now,
		})
	}

	done := make(chan struct{})
	go func() {
		m.actorWG.Wait()
		close(done)
	}()

	select {
	case <-done:
		m.baseCancel()
		return nil
	case <-ctx.Done():
		m.baseCancel()
		return ctx.Err()
	}
}

func (m *Manager) trackHostedLocked(userID uuid.UUID, code string) {
	set, ok := m.hostedByUser[userID]
	if !ok {
		set = make(map[string]struct{})
		m.hostedByUser[userID] = set
	}
	set[code] = struct{}{}
}

func (m *Manager) transferHost(code string, oldHostID, newHostID uuid.UUID) {
	if oldHostID == newHostID {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if set, ok := m.hostedByUser[oldHostID]; ok {
		delete(set, code)
		if len(set) == 0 {
			delete(m.hostedByUser, oldHostID)
		}
	}
	if newHostID != uuid.Nil {
		m.trackHostedLocked(newHostID, code)
	}
}

func (m *Manager) unregisterRoom(code string, hostID uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rooms, code)
	if set, ok := m.hostedByUser[hostID]; ok {
		delete(set, code)
		if len(set) == 0 {
			delete(m.hostedByUser, hostID)
		}
	}
}

func (m *Manager) trackSoloLocked(userID, sessionID uuid.UUID) {
	set, ok := m.solosByUser[userID]
	if !ok {
		set = make(map[uuid.UUID]struct{})
		m.solosByUser[userID] = set
	}
	set[sessionID] = struct{}{}
}

func (m *Manager) unregisterSolo(sessionID, userID uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.solos, sessionID)
	if set, ok := m.solosByUser[userID]; ok {
		delete(set, sessionID)
		if len(set) == 0 {
			delete(m.solosByUser, userID)
		}
	}
}
