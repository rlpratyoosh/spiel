package auth

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/redisstore"
)

const (
	DefaultRevalidateInterval = 30 * time.Second
	sessionCleanupEveryTicks  = 20
	wsCloseSessionRevoked     = websocket.StatusCode(4001)
	wsCloseReasonRevoked      = "session_revoked"
	minResubscribeBackoff     = 1 * time.Second
	maxResubscribeBackoff     = 30 * time.Second
)

type SessionRef struct {
	TokenHash []byte
	UserID    uuid.UUID
}

type RevocationHandler interface {
	DisconnectSession(tokenHash []byte, code websocket.StatusCode, reason string)
	DisconnectUser(userID uuid.UUID, code websocket.StatusCode, reason string)
	HandleUserDeleted(ctx context.Context, userID uuid.UUID)
	ActiveSessions() []SessionRef
}

type Revalidator struct {
	auth     *Service
	pubsub   *redisstore.PubSub
	handler  RevocationHandler
	interval time.Duration
}

func NewRevalidator(authSvc *Service, pubsub *redisstore.PubSub, handler RevocationHandler) *Revalidator {
	return &Revalidator{
		auth:     authSvc,
		pubsub:   pubsub,
		handler:  handler,
		interval: DefaultRevalidateInterval,
	}
}

func (r *Revalidator) Run(ctx context.Context) error {
	if r == nil || r.handler == nil {
		return nil
	}

	var (
		msgs        <-chan []byte
		unsub       func() error
		retryTimer  *time.Timer
		retryCh     <-chan time.Time
		backoff     = minResubscribeBackoff
		cleanupTick = 0
	)
	closeSub := func() {
		if unsub != nil {
			_ = unsub()
			unsub = nil
		}
		msgs = nil
	}
	scheduleResub := func() {
		if r.pubsub == nil {
			return
		}
		if retryTimer != nil {
			retryTimer.Stop()
		}
		retryTimer = time.NewTimer(backoff)
		retryCh = retryTimer.C
		backoff *= 2
		if backoff > maxResubscribeBackoff {
			backoff = maxResubscribeBackoff
		}
	}
	trySubscribe := func() {
		if r.pubsub == nil {
			return
		}
		closeSub()
		ch, fn, err := r.pubsub.Subscribe(ctx, redisstore.ChannelAuthRevocations)
		if err != nil {
			scheduleResub()
			return
		}
		msgs = ch
		unsub = fn
		backoff = minResubscribeBackoff
		retryCh = nil
	}

	trySubscribe()
	defer func() {
		if retryTimer != nil {
			retryTimer.Stop()
		}
		closeSub()
	}()

	interval := r.interval
	if interval <= 0 {
		interval = DefaultRevalidateInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-retryCh:
			trySubscribe()
		case raw, ok := <-msgs:
			if !ok {
				closeSub()
				scheduleResub()
				continue
			}
			r.handleMessage(ctx, raw)
		case <-ticker.C:
			r.revalidateActive(ctx)
			cleanupTick++
			if cleanupTick >= sessionCleanupEveryTicks && r.auth != nil {
				cleanupTick = 0
				_, _ = r.auth.CleanupExpiredSessions(ctx)
			}
		}
	}
}

func (r *Revalidator) handleMessage(ctx context.Context, raw []byte) {
	var evt redisstore.RevocationEvent
	if err := json.Unmarshal(raw, &evt); err != nil {
		return
	}
	switch evt.Reason {
	case redisstore.RevocationPasswd:
		r.handler.DisconnectUser(evt.UserID, wsCloseSessionRevoked, wsCloseReasonRevoked)
	case redisstore.RevocationDelete:
		r.handler.DisconnectUser(evt.UserID, wsCloseSessionRevoked, wsCloseReasonRevoked)
		r.handler.HandleUserDeleted(ctx, evt.UserID)
	}
}

func (r *Revalidator) revalidateActive(ctx context.Context) {
	if r.auth == nil {
		return
	}
	refs := r.handler.ActiveSessions()
	for _, ref := range refs {
		if _, err := r.auth.ValidateSessionByHash(ctx, ref.TokenHash); err != nil {
			if appErr, ok := apperr.As(err); ok && appErr.Code == apperr.CodeUnauthorized {
				r.handler.DisconnectSession(ref.TokenHash, wsCloseSessionRevoked, wsCloseReasonRevoked)
				exists, existsErr := r.auth.userExists(ctx, ref.UserID)
				if existsErr == nil && !exists {
					r.handler.HandleUserDeleted(ctx, ref.UserID)
				}
				continue
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return
			}
		}
	}
}
