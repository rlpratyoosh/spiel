package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	SessionCookieName = "spiel_session"
	sessionTokenBytes = 32
)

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

func GenerateSessionToken() (raw string, tokenHash []byte, err error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, fmt.Errorf("generate session token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	return raw, sum[:], nil
}

func HashSessionToken(raw string) ([]byte, error) {
	if raw == "" {
		return nil, errors.New("session token is empty")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(decoded) != sessionTokenBytes {
		return nil, errors.New("invalid session token format")
	}
	sum := sha256.Sum256([]byte(raw))
	return sum[:], nil
}
