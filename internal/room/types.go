package room

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"spiel/internal/auth"
	"spiel/internal/game"
	"spiel/internal/redisstore"
	"spiel/internal/stats"
)

const (
	ActionQueueCap   = 256
	MaxRoomOccupancy = 16
	MaxHostedRooms   = 5
	MaxSoloSessions  = 5
	KickCooldown     = 5 * time.Minute
	CodeAlphabet     = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	CodeLength       = 4
	maxCodeRetries   = 10

	msgLobbySelectGame    = "lobby.select_game"
	msgLobbySetReady      = "lobby.set_ready"
	msgLobbyStart         = "lobby.start"
	msgLobbyReturnToLobby = "lobby.return_to_lobby"
	msgLobbyKick          = "lobby.kick"
	msgLobbyLeave         = "lobby.leave"
	msgGameAction         = "game.action"

	msgRoomSnapshot  = "room.snapshot"
	msgGameState     = "game.state"
	msgGameEvent     = "game.event"
	msgMatchFinished = "match.finished"
	msgError         = "error"
)

type ActionCommand struct {
	UserID  uuid.UUID
	Type    string
	Payload json.RawMessage
	ReplyCh chan error
}

type ControlKind int

const (
	CtrlTick ControlKind = iota
	CtrlJoin
	CtrlRollbackJoin
	CtrlSnapshot
	CtrlUserConnected
	CtrlUserDisconnected
	CtrlGraceExpired
	CtrlAbandonAllDisconnected
	CtrlLeave
	CtrlKick
	CtrlUserDeleted
	CtrlShutdown
)

type joinResult struct {
	snap       *RoomSnapshot
	channel    string
	newlyAdded bool
	err        error
}

type snapshotResult struct {
	snap    *RoomSnapshot
	channel string
}

type ControlCommand struct {
	Kind      ControlKind
	UserID    uuid.UUID
	User      auth.User
	At        time.Time
	TimerSeq  uint64
	JoinCh    chan joinResult
	SnapCh    chan snapshotResult
	Done      chan error
}

type PlayerSnapshot struct {
	UserID      uuid.UUID             `json:"user_id"`
	Username    string                `json:"username"`
	DisplayName string                `json:"display_name"`
	AvatarColor string                `json:"avatar_color"`
	Status      redisstore.SeatStatus `json:"status"`
	Ready       bool                  `json:"ready"`
	JoinSeq     uint64                `json:"join_seq"`
	IsHost      bool                  `json:"is_host"`
}

type RoomSnapshot struct {
	Code          string                `json:"code,omitempty"`
	SessionID     *uuid.UUID            `json:"session_id,omitempty"`
	Mode          game.Mode             `json:"mode"`
	Status        redisstore.RoomStatus `json:"status"`
	HostID        uuid.UUID             `json:"host_id"`
	SelectedGame  string                `json:"selected_game"`
	GameConfig    json.RawMessage       `json:"game_config"`
	Players       []PlayerSnapshot      `json:"players"`
	SessionScores map[uuid.UUID]int     `json:"session_scores"`
	Seq           uint64                `json:"seq"`
	GameState     json.RawMessage       `json:"game_state,omitempty"`
	ServerNowMs   int64                 `json:"server_now_ms"`
}

type RoomPreview struct {
	Code         string                `json:"code"`
	Status       redisstore.RoomStatus `json:"status"`
	SelectedGame string                `json:"selected_game"`
	PlayerCount  int                   `json:"player_count"`
	MaxOccupancy int                   `json:"max_occupancy"`
	HostName     string                `json:"host_name"`
}

type SoloStartResult struct {
	SessionID uuid.UUID `json:"session_id"`
	Resumed   bool      `json:"resumed"`
}

type UserLookupFunc func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]auth.User, error)

type ManagerDeps struct {
	Registry       *game.Registry
	RoomStore      *redisstore.RoomStore
	SoloStore      *redisstore.SoloStore
	PubSub         *redisstore.PubSub
	Stats          *stats.Service
	LookupUsers    UserLookupFunc
	DailySalt      string
	ReconnectGrace time.Duration
	RoomIdleTTL    time.Duration
	Logger         *slog.Logger
}

type Manager struct {
	mu             sync.RWMutex
	rooms          map[string]*Actor
	solos          map[uuid.UUID]*Actor
	hostedByUser   map[uuid.UUID]map[string]struct{}
	solosByUser    map[uuid.UUID]map[uuid.UUID]struct{}
	shuttingDown   bool
	registry       *game.Registry
	roomStore      *redisstore.RoomStore
	soloStore      *redisstore.SoloStore
	pubsub         *redisstore.PubSub
	stats          *stats.Service
	lookupUsers    UserLookupFunc
	dailySalt      string
	reconnectGrace time.Duration
	roomIdleTTL    time.Duration
	logger         *slog.Logger
	actorWG        sync.WaitGroup
	baseCtx        context.Context
	baseCancel     context.CancelFunc
}
