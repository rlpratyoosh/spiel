package auth

import (
	"context"
	"errors"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

const SessionCookieName = "spiel_session"

var ErrNotImplemented = errors.New("not implemented")

type User struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	AvatarColor string    `json:"avatar_color"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
}

type Session struct {
	TokenHash []byte
	User      User
	ExpiresAt time.Time
}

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

type Service struct{}
