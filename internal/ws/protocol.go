package ws

import (
	"encoding/json"
	"time"

	"github.com/coder/websocket"
)

const (
	MaxFrameBytes       = 16 * 1024
	MaxMsgsPerSecond    = 20
	KeepaliveInterval   = 25 * time.Second
	MaxTabsPerUserScope = 3

	CloseSessionRevoked websocket.StatusCode = 4001
	CloseKicked         websocket.StatusCode = 4003

	MsgLobbySelectGame    = "lobby.select_game"
	MsgLobbySetReady      = "lobby.set_ready"
	MsgLobbyStart         = "lobby.start"
	MsgLobbyReturnToLobby = "lobby.return_to_lobby"
	MsgLobbyKick          = "lobby.kick"
	MsgLobbyLeave         = "lobby.leave"
	MsgGameAction         = "game.action"
	MsgPing               = "ping"

	MsgRoomSnapshot  = "room.snapshot"
	MsgGameState     = "game.state"
	MsgGameEvent     = "game.event"
	MsgMatchFinished = "match.finished"
	MsgPong          = "pong"
	MsgError         = "error"
)

type ClientMessage struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type ServerMessage struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type Hub struct{}
type Handler struct{}
