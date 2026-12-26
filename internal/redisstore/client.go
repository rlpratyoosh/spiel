package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	ChannelAuthRevocations = "spiel:auth:revocations"
	RoomScanPattern        = "spiel:room:????"
	SoloScanPattern        = "spiel:solo:*"
)

var ErrNotImplemented = errors.New("not implemented")

func RoomMetaKey(code string) string       { return "spiel:room:" + code }
func RoomPlayersKey(code string) string    { return "spiel:room:" + code + ":players" }
func RoomKicksKey(code string) string      { return "spiel:room:" + code + ":kicks" }
func RoomMatchKey(code string) string      { return "spiel:room:" + code + ":match" }
func RoomEventsChannel(code string) string { return "spiel:room:" + code + ":events" }

func SoloMetaKey(sessionID string) string       { return "spiel:solo:" + sessionID }
func SoloMatchKey(sessionID string) string      { return "spiel:solo:" + sessionID + ":match" }
func SoloEventsChannel(sessionID string) string { return "spiel:solo:" + sessionID + ":events" }

type Client struct {
	rdb *redis.Client
}

func Open(ctx context.Context, redisURL string) (*Client, error) { return nil, ErrNotImplemented }
func (c *Client) Raw() *redis.Client                             { return c.rdb }
func (c *Client) Ping(ctx context.Context) error                 { return ErrNotImplemented }
func (c *Client) Close() error                                   { return ErrNotImplemented }
func IsNotFound(err error) bool                                  { return errors.Is(err, redis.Nil) }
func WrapUnavailable(err error) error                            { return err }

type RoomStatus string

const (
	RoomStatusLobby     RoomStatus = "lobby"
	RoomStatusPlaying   RoomStatus = "playing"
	RoomStatusPostMatch RoomStatus = "postmatch"
)

type SeatStatus string

const (
	SeatConnected    SeatStatus = "connected"
	SeatReconnecting SeatStatus = "reconnecting"
	SeatSpectating   SeatStatus = "spectating"
	SeatForfeited    SeatStatus = "forfeited"
)

type RoomRecord struct {
	Code                  string            `json:"code"`
	HostID                uuid.UUID         `json:"host_id"`
	Status                RoomStatus        `json:"status"`
	SelectedGame          string            `json:"selected_game"`
	GameConfig            json.RawMessage   `json:"game_config"`
	CurrentMatchID        *uuid.UUID        `json:"current_match_id,omitempty"`
	CurrentMatchSeed      int64             `json:"current_match_seed,omitempty"`
	CurrentMatchStartedAt *time.Time        `json:"current_match_started_at,omitempty"`
	SessionScores         map[uuid.UUID]int `json:"session_scores"`
	NextJoinSeq           uint64            `json:"next_join_seq"`
	Seq                   uint64            `json:"seq"`
	CreatedAt             time.Time         `json:"created_at"`
}

type PlayerSeat struct {
	UserID         uuid.UUID  `json:"user_id"`
	Status         SeatStatus `json:"status"`
	Ready          bool       `json:"ready"`
	JoinSeq        uint64     `json:"join_seq"`
	DisconnectedAt *time.Time `json:"disconnected_at,omitempty"`
	TabCount       int        `json:"tab_count"`
}

type SoloRecord struct {
	SessionID             uuid.UUID       `json:"session_id"`
	UserID                uuid.UUID       `json:"user_id"`
	GameSlug              string          `json:"game_slug"`
	Mode                  string          `json:"mode"`
	PlayDate              string          `json:"play_date,omitempty"`
	Status                RoomStatus      `json:"status"`
	Config                json.RawMessage `json:"config"`
	CurrentMatchID        *uuid.UUID      `json:"current_match_id,omitempty"`
	CurrentMatchSeed      int64           `json:"current_match_seed,omitempty"`
	CurrentMatchStartedAt *time.Time      `json:"current_match_started_at,omitempty"`
	SeenIDs               []string        `json:"seen_ids,omitempty"`
	Seq                   uint64          `json:"seq"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

type Envelope struct {
	Seq             uint64            `json:"seq"`
	Ephemeral       bool              `json:"ephemeral,omitempty"`
	TargetUserID    *uuid.UUID        `json:"target_user_id,omitempty"`
	PersonalStreaks map[uuid.UUID]int `json:"personal_streaks,omitempty"`
	Message         json.RawMessage   `json:"message"`
}

type RevocationReason string

const (
	RevocationPasswd RevocationReason = "passwd"
	RevocationDelete RevocationReason = "delete"
)

type RevocationEvent struct {
	UserID uuid.UUID        `json:"user_id"`
	Reason RevocationReason `json:"reason"`
}

type PubSub struct {
	client *Client
}

func NewPubSub(client *Client) *PubSub { return &PubSub{client: client} }
func (p *PubSub) PublishEnvelope(ctx context.Context, channel string, env Envelope) error {
	return ErrNotImplemented
}
func (p *PubSub) PublishRevocation(ctx context.Context, evt RevocationEvent) error {
	return ErrNotImplemented
}
func (p *PubSub) Subscribe(ctx context.Context, channel string) (<-chan []byte, func() error, error) {
	return nil, nil, ErrNotImplemented
}
