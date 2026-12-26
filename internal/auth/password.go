package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"spiel/internal/apperr"
)

const (
	ArgonMemoryKiB   uint32 = 32 * 1024
	ArgonIterations  uint32 = 3
	ArgonParallelism uint8  = 1
	ArgonSaltLen     int    = 16
	ArgonKeyLen      int    = 32
	MinPasswordBytes int    = 8
	MaxPasswordBytes int    = 128
	ArgonMaxConc     int    = 2
	ArgonAcquireWait        = 250 * time.Millisecond
)

type PasswordHasher struct {
	sem       chan struct{}
	dummyHash string
}

func NewPasswordHasher() (*PasswordHasher, error) {
	dummyHash, err := hashPasswordRaw("spiel-dummy-password-placeholder")
	if err != nil {
		return nil, fmt.Errorf("compute dummy hash: %w", err)
	}
	return &PasswordHasher{
		sem:       make(chan struct{}, ArgonMaxConc),
		dummyHash: dummyHash,
	}, nil
}

func ValidatePasswordLength(password string) error {
	n := len(password)
	if n < MinPasswordBytes || n > MaxPasswordBytes {
		return apperr.New(
			apperr.CodeInvalidRequest,
			fmt.Sprintf("password must be between %d and %d UTF-8 bytes", MinPasswordBytes, MaxPasswordBytes),
		)
	}
	return nil
}

func (h *PasswordHasher) acquire(ctx context.Context) (func(), error) {
	timer := time.NewTimer(ArgonAcquireWait)
	defer timer.Stop()

	select {
	case h.sem <- struct{}{}:
		return func() { <-h.sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, apperr.WithRetryAfter(
			apperr.New(apperr.CodeAuthBusy, "authentication service busy, try again shortly"),
			1,
		)
	}
}

func (h *PasswordHasher) Hash(ctx context.Context, password string) (string, error) {
	if err := ValidatePasswordLength(password); err != nil {
		return "", err
	}
	release, err := h.acquire(ctx)
	if err != nil {
		return "", err
	}
	defer release()

	return hashPasswordRaw(password)
}

func (h *PasswordHasher) Verify(ctx context.Context, password, encodedHash string) (bool, error) {
	memory, iterations, parallelism, salt, expectedKey, err := parseArgon2idHash(encodedHash)
	if err != nil {
		return false, err
	}
	release, err := h.acquire(ctx)
	if err != nil {
		return false, err
	}
	defer release()

	key := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(expectedKey)))
	return subtle.ConstantTimeCompare(key, expectedKey) == 1, nil
}

func (h *PasswordHasher) VerifyDummy(ctx context.Context, password string) error {
	_, err := h.Verify(ctx, password, h.dummyHash)
	return err
}

func hashPasswordRaw(password string) (string, error) {
	salt := make([]byte, ArgonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate argon2 salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, ArgonIterations, ArgonMemoryKiB, ArgonParallelism, uint32(ArgonKeyLen))
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Key := base64.RawStdEncoding.EncodeToString(key)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, ArgonMemoryKiB, ArgonIterations, ArgonParallelism, b64Salt, b64Key,
	), nil
}

func parseArgon2idHash(encoded string) (memory, iterations uint32, parallelism uint8, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id hash format")
	}

	var version int
	if _, err = fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return 0, 0, 0, nil, nil, errors.New("unsupported argon2id version")
	}

	if _, err = fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id parameters")
	}
	if memory == 0 || iterations == 0 || parallelism == 0 {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id parameters: must be positive")
	}

	salt, err = base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id salt")
	}

	key, err = base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(key) == 0 {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id key")
	}

	return memory, iterations, parallelism, salt, key, nil
}
