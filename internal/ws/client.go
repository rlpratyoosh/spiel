package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/redisstore"
	"spiel/internal/room"
)

const (
	clientSendBuffer   = 64
	writeTimeout       = 5 * time.Second
	pingTimeout        = 10 * time.Second
	ttlRefreshInterval = 30 * time.Second
	ttlRefreshTimeout  = 2 * time.Second
)

type msgRateLimiter struct {
	tokens   float64
	maxBurst float64
	rate     float64
	last     time.Time
}

func newMsgRateLimiter(perSec int) *msgRateLimiter {
	f := float64(perSec)
	return &msgRateLimiter{
		tokens:   f,
		maxBurst: f,
		rate:     f,
		last:     time.Now(),
	}
}

func (l *msgRateLimiter) Allow(now time.Time) bool {
	elapsed := now.Sub(l.last).Seconds()
	if elapsed > 0 {
		l.tokens = math.Min(l.maxBurst, l.tokens+elapsed*l.rate)
	}
	l.last = now
	if l.tokens >= 1.0 {
		l.tokens -= 1.0
		return true
	}
	return false
}

type Client struct {
	conn        *websocket.Conn
	hub         *Hub
	actor       *room.Actor
	redis       *redisstore.Client
	userID      uuid.UUID
	sessionHash []byte
	scopeKey    string
	isRoom      bool
	roomCode    string
	soloID      uuid.UUID
	roomIdleTTL    time.Duration
	lastTTLRefresh time.Time
	send           chan []byte
	closeOnce      sync.Once
	logger         *slog.Logger
}

func (c *Client) Enqueue(msg []byte) bool {
	select {
	case c.send <- msg:
		return true
	default:
		c.Close(websocket.StatusGoingAway, "slow consumer")
		return false
	}
}

func (c *Client) sendServerMessage(msgType string, payload any) {
	b, err := json.Marshal(ServerMessage{Type: msgType, Payload: payload})
	if err != nil {
		return
	}
	c.Enqueue(b)
}

func (c *Client) sendError(code apperr.Code, message string) {
	c.sendServerMessage(MsgError, map[string]string{
		"code":    string(code),
		"message": message,
	})
}

func (c *Client) Close(code websocket.StatusCode, reason string) {
	c.closeOnce.Do(func() {
		_ = c.conn.Close(code, reason)
	})
}

func (c *Client) readLoop(ctx context.Context) {
	c.conn.SetReadLimit(MaxFrameBytes)
	limiter := newMsgRateLimiter(MaxMsgsPerSecond)

	for {
		typ, data, err := c.conn.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			c.sendError(apperr.CodeInvalidRequest, "only text frames are supported")
			continue
		}
		if !limiter.Allow(time.Now()) {
			c.sendError(apperr.CodeRateLimited, "message rate limit exceeded")
			continue
		}

		var msg ClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			c.sendError(apperr.CodeInvalidRequest, "malformed JSON message")
			continue
		}

		c.handleMessage(ctx, msg)
	}
}

func (c *Client) handleMessage(ctx context.Context, msg ClientMessage) {
	switch msg.Type {
	case MsgPing:
		var pingReq struct {
			ClientTS int64 `json:"client_ts"`
		}
		if len(msg.Payload) > 0 {
			_ = json.Unmarshal(msg.Payload, &pingReq)
		}
		c.maybeRefreshTTL(ctx)
		resp := map[string]int64{
			"server_now_ms": time.Now().UTC().UnixMilli(),
		}
		if pingReq.ClientTS > 0 {
			resp["client_ts"] = pingReq.ClientTS
		}
		c.sendServerMessage(MsgPong, resp)

	case MsgLobbyLeave:
		if c.actor == nil {
			return
		}
		c.actor.EnqueueControl(room.ControlCommand{
			Kind:   room.CtrlLeave,
			UserID: c.userID,
			At:     time.Now().UTC(),
		})

	case MsgLobbySelectGame, MsgLobbySetReady, MsgLobbyStart, MsgLobbyReturnToLobby, MsgGameAction:
		if c.actor == nil {
			return
		}
		if err := c.actor.EnqueueAction(room.ActionCommand{
			UserID:  c.userID,
			Type:    msg.Type,
			Payload: msg.Payload,
		}); err != nil {
			if ae, ok := apperr.As(err); ok {
				c.sendError(ae.Code, ae.Message)
			} else {
				c.sendError(apperr.CodeActorOverloaded, err.Error())
			}
		}

	case MsgLobbyKick:
		if c.actor == nil {
			return
		}
		var req struct {
			UserID uuid.UUID `json:"user_id"`
		}
		_ = json.Unmarshal(msg.Payload, &req)
		replyCh := make(chan error, 1)
		if err := c.actor.EnqueueAction(room.ActionCommand{
			UserID:  c.userID,
			Type:    msg.Type,
			Payload: msg.Payload,
			ReplyCh: replyCh,
		}); err != nil {
			if ae, ok := apperr.As(err); ok {
				c.sendError(ae.Code, ae.Message)
			} else {
				c.sendError(apperr.CodeActorOverloaded, err.Error())
			}
			return
		}
		go func() {
			select {
			case err := <-replyCh:
				if err != nil {
					if ae, ok := apperr.As(err); ok {
						c.sendError(ae.Code, ae.Message)
					} else {
						c.sendError(apperr.CodeInvalidRequest, err.Error())
					}
					return
				}
				if req.UserID != uuid.Nil {
					c.hub.KickUserFromScope(c.scopeKey, req.UserID, CloseKicked, "kicked")
				}
			case <-ctx.Done():
			}
		}()

	default:
		c.sendError(apperr.CodeInvalidRequest, "unknown message type")
	}
}

func (c *Client) writeLoop(ctx context.Context) {
	ticker := time.NewTicker(KeepaliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-c.send:
			if !ok {
				return
			}
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		case <-ticker.C:
			pctx, cancel := context.WithTimeout(ctx, pingTimeout)
			err := c.conn.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func (c *Client) maybeRefreshTTL(ctx context.Context) {
	if c.redis == nil || c.roomIdleTTL <= 0 {
		return
	}
	now := time.Now()
	if !c.lastTTLRefresh.IsZero() && now.Sub(c.lastTTLRefresh) < ttlRefreshInterval {
		return
	}
	c.lastTTLRefresh = now
	go func() {
		rctx, cancel := context.WithTimeout(ctx, ttlRefreshTimeout)
		defer cancel()
		c.refreshTTL(rctx)
	}()
}

func (c *Client) refreshTTL(ctx context.Context) {
	if c.redis == nil || c.roomIdleTTL <= 0 {
		return
	}
	if c.isRoom {
		store := redisstore.NewRoomStore(c.redis, c.roomIdleTTL)
		_ = store.RefreshTTL(ctx, c.roomCode)
	} else if c.soloID != uuid.Nil {
		store := redisstore.NewSoloStore(c.redis, c.roomIdleTTL)
		_ = store.RefreshTTL(ctx, c.soloID)
	}
}
