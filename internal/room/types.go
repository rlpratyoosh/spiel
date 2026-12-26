package room

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"spiel/internal/game"
	"spiel/internal/redisstore"
)

const (
	ActionQueueCap   = 256
	MaxRoomOccupancy = 16
	MaxHostedRooms   = 5
	MaxSoloSessions  = 5
	KickCooldown     = 5 * time.Minute
	CodeAlphabet     = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	CodeLength       = 4
)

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

type Manager struct{}
