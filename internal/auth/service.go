package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/internal/apperr"
	"spiel/internal/redisstore"
)

const (
	minDisplayNameRunes = 1
	maxDisplayNameRunes = 64
)

var (
	ErrRevocationPublishFailed = errors.New("revocation publish failed")
	usernameRE        = regexp.MustCompile(`^[a-z0-9._-]{2,32}$`)
)

type Service struct {
	pool          *pgxpool.Pool
	hasher        *PasswordHasher
	pubsub        *redisstore.PubSub
	sessionTTL    time.Duration
	secureCookies bool
}

func NewService(
	pool *pgxpool.Pool,
	hasher *PasswordHasher,
	pubsub *redisstore.PubSub,
	sessionTTL time.Duration,
	secureCookies bool,
) *Service {
	return &Service{
		pool:          pool,
		hasher:        hasher,
		pubsub:        pubsub,
		sessionTTL:    sessionTTL,
		secureCookies: secureCookies,
	}
}

func ValidateUsername(username string) error {
	if !usernameRE.MatchString(username) {
		return apperr.New(apperr.CodeInvalidRequest, "username must match ^[a-z0-9._-]{2,32}$")
	}
	return nil
}

func ValidateDisplayName(displayName string) error {
	n := utf8.RuneCountInString(displayName)
	if n < minDisplayNameRunes || n > maxDisplayNameRunes {
		return apperr.New(
			apperr.CodeInvalidRequest,
			fmt.Sprintf("display_name must be between %d and %d UTF-8 characters", minDisplayNameRunes, maxDisplayNameRunes),
		)
	}
	return nil
}

func (s *Service) Login(ctx context.Context, username, password string) (*User, string, time.Time, error) {
	if s == nil || s.pool == nil || s.hasher == nil {
		return nil, "", time.Time{}, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}

	if len(password) > MaxPasswordBytes {
		return nil, "", time.Time{}, apperr.New(apperr.CodeInvalidCredentials, "invalid credentials")
	}

	normalized := strings.ToLower(strings.TrimSpace(username))
	if normalized == "" {
		if err := s.hasher.VerifyDummy(ctx, password); err != nil {
			return nil, "", time.Time{}, err
		}
		return nil, "", time.Time{}, apperr.New(apperr.CodeInvalidCredentials, "invalid credentials")
	}

	var u User
	var passwordHash string
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, display_name, avatar_color, role, created_at, password_hash
		FROM users
		WHERE username = $1`, normalized).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.AvatarColor, &u.Role, &u.CreatedAt, &passwordHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if derr := s.hasher.VerifyDummy(ctx, password); derr != nil {
				return nil, "", time.Time{}, derr
			}
			return nil, "", time.Time{}, apperr.New(apperr.CodeInvalidCredentials, "invalid credentials")
		}
		return nil, "", time.Time{}, fmt.Errorf("query user: %w", err)
	}

	ok, err := s.hasher.Verify(ctx, password, passwordHash)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	if !ok {
		return nil, "", time.Time{}, apperr.New(apperr.CodeInvalidCredentials, "invalid credentials")
	}

	rawToken, tokenHash, err := GenerateSessionToken()
	if err != nil {
		return nil, "", time.Time{}, fmt.Errorf("generate session: %w", err)
	}

	expiresAt := time.Now().UTC().Add(s.sessionTTL)
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, $3)`,
		tokenHash, u.ID, expiresAt); err != nil {
		return nil, "", time.Time{}, fmt.Errorf("insert session: %w", err)
	}

	return &u, rawToken, expiresAt, nil
}

func (s *Service) Logout(ctx context.Context, rawToken string) (tokenHash []byte, err error) {
	if s == nil || s.pool == nil {
		return nil, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}
	tokenHash, err = HashSessionToken(rawToken)
	if err != nil {
		return nil, apperr.New(apperr.CodeUnauthorized, "invalid session")
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash); err != nil {
		return nil, fmt.Errorf("delete session: %w", err)
	}
	return tokenHash, nil
}

func (s *Service) ValidateSession(ctx context.Context, rawToken string) (*Session, error) {
	tokenHash, err := HashSessionToken(rawToken)
	if err != nil {
		return nil, apperr.New(apperr.CodeUnauthorized, "invalid session")
	}
	return s.ValidateSessionByHash(ctx, tokenHash)
}

func (s *Service) ValidateSessionByHash(ctx context.Context, tokenHash []byte) (*Session, error) {
	if s == nil || s.pool == nil {
		return nil, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}
	if len(tokenHash) == 0 {
		return nil, apperr.New(apperr.CodeUnauthorized, "invalid session")
	}

	var sess Session
	err := s.pool.QueryRow(ctx, `
		SELECT s.token_hash, s.expires_at, u.id, u.username, u.display_name, u.avatar_color, u.role, u.created_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > NOW()`, tokenHash).
		Scan(
			&sess.TokenHash,
			&sess.ExpiresAt,
			&sess.User.ID,
			&sess.User.Username,
			&sess.User.DisplayName,
			&sess.User.AvatarColor,
			&sess.User.Role,
			&sess.User.CreatedAt,
		)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.New(apperr.CodeUnauthorized, "session expired or revoked")
		}
		return nil, fmt.Errorf("validate session: %w", err)
	}
	return &sess, nil
}

func (s *Service) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	if s == nil || s.pool == nil {
		return 0, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= NOW()`)
	if err != nil {
		return 0, fmt.Errorf("cleanup expired sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (s *Service) SetSessionCookie(w http.ResponseWriter, rawToken string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.secureCookies,
		Expires:  expiresAt.UTC(),
	})
}

func (s *Service) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.secureCookies,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
	})
}

func (s *Service) AddUser(ctx context.Context, username, displayName, password string, admin bool) (*User, error) {
	if s == nil || s.pool == nil || s.hasher == nil {
		return nil, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}

	normalized := strings.ToLower(strings.TrimSpace(username))
	if err := ValidateUsername(normalized); err != nil {
		return nil, err
	}

	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = normalized
	}
	if err := ValidateDisplayName(displayName); err != nil {
		return nil, err
	}

	passwordHash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return nil, err
	}

	role := "user"
	if admin {
		role = "admin"
	}

	u := User{
		ID:          uuid.New(),
		Username:    normalized,
		DisplayName: displayName,
		AvatarColor: AvatarColorForUsername(normalized),
		Role:        role,
	}

	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (id, username, display_name, avatar_color, password_hash, role)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at`,
		u.ID, u.Username, u.DisplayName, u.AvatarColor, passwordHash, u.Role).
		Scan(&u.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, apperr.New(apperr.CodeInvalidRequest, fmt.Sprintf("username %q already exists", normalized))
		}
		return nil, fmt.Errorf("insert user: %w", err)
	}
	return &u, nil
}

func (s *Service) SetPassword(ctx context.Context, username, password string) (uuid.UUID, error) {
	if s == nil || s.pool == nil || s.hasher == nil {
		return uuid.Nil, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}

	normalized := strings.ToLower(strings.TrimSpace(username))
	if err := ValidateUsername(normalized); err != nil {
		return uuid.Nil, err
	}

	passwordHash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return uuid.Nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("begin set password tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE users
		SET password_hash = $1
		WHERE username = $2
		RETURNING id`, passwordHash, normalized).Scan(&userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, apperr.New(apperr.CodeNotFound, fmt.Sprintf("user %q not found", normalized))
		}
		return uuid.Nil, fmt.Errorf("update password: %w", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return uuid.Nil, fmt.Errorf("revoke sessions: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, fmt.Errorf("commit set password tx: %w", err)
	}

	if s.pubsub != nil {
		if err := s.pubsub.PublishRevocation(ctx, redisstore.RevocationEvent{
			UserID: userID,
			Reason: redisstore.RevocationPasswd,
		}); err != nil {
			return userID, fmt.Errorf("%w: publish passwd revocation: %w", ErrRevocationPublishFailed, err)
		}
	}
	return userID, nil
}

func (s *Service) DeleteUser(ctx context.Context, username string) (uuid.UUID, error) {
	if s == nil || s.pool == nil {
		return uuid.Nil, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}

	normalized := strings.ToLower(strings.TrimSpace(username))
	if err := ValidateUsername(normalized); err != nil {
		return uuid.Nil, err
	}

	var userID uuid.UUID
	err := s.pool.QueryRow(ctx, `DELETE FROM users WHERE username = $1 RETURNING id`, normalized).Scan(&userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, apperr.New(apperr.CodeNotFound, fmt.Sprintf("user %q not found", normalized))
		}
		return uuid.Nil, fmt.Errorf("delete user: %w", err)
	}

	if s.pubsub != nil {
		if err := s.pubsub.PublishRevocation(ctx, redisstore.RevocationEvent{
			UserID: userID,
			Reason: redisstore.RevocationDelete,
		}); err != nil {
			return userID, fmt.Errorf("%w: publish delete revocation: %w", ErrRevocationPublishFailed, err)
		}
	}
	return userID, nil
}

func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	if s == nil || s.pool == nil {
		return nil, apperr.New(apperr.CodeInternalError, "auth service not initialized")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, username, display_name, avatar_color, role, created_at
		FROM users
		ORDER BY username ASC`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.AvatarColor, &u.Role, &u.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	return users, nil
}

func (s *Service) userExists(ctx context.Context, userID uuid.UUID) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists)
	return exists, err
}
