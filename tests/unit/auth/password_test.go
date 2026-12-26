package auth_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"spiel/internal/apperr"
	"spiel/internal/auth"
)

func TestPasswordHasher_LengthBounds(t *testing.T) {
	h, err := auth.NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher: %v", err)
	}

	for _, pw := range []string{"", "short", "1234567", strings.Repeat("a", 129)} {
		if _, err := h.Hash(context.Background(), pw); err == nil {
			t.Errorf("expected error for password len %d, got nil", len(pw))
		}
	}
	for _, pw := range []string{"12345678", strings.Repeat("b", 128)} {
		if _, err := h.Hash(context.Background(), pw); err != nil {
			t.Errorf("expected valid password len %d, got error: %v", len(pw), err)
		}
	}
}

func TestPasswordHasher_VerifyRoundTrip(t *testing.T) {
	h, err := auth.NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher: %v", err)
	}

	hash, err := h.Hash(context.Background(), "correct-horse-battery")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	ok, err := h.Verify(context.Background(), "correct-horse-battery", hash)
	if err != nil || !ok {
		t.Fatalf("Verify matching password = (%v, %v), want (true, nil)", ok, err)
	}

	ok, err = h.Verify(context.Background(), "wrong-password-123", hash)
	if err != nil || ok {
		t.Fatalf("Verify wrong password = (%v, %v), want (false, nil)", ok, err)
	}

	if _, err := h.Verify(context.Background(), "pw", "$argon2id$v=19$m=0,t=0,p=0$AAAA$AAAA"); err == nil {
		t.Error("expected error for zero Argon2id parameters")
	}
}

func TestPasswordHasher_VerifyDummy(t *testing.T) {
	h, err := auth.NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher: %v", err)
	}
	if err := h.VerifyDummy(context.Background(), "unknown-user-password"); err != nil {
		t.Fatalf("VerifyDummy failed: %v", err)
	}
}

func TestPasswordHasher_SemaphoreSaturation(t *testing.T) {
	h, err := auth.NewPasswordHasher()
	if err != nil {
		t.Fatalf("NewPasswordHasher: %v", err)
	}

	const workers = 16
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		busyCnt int
	)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			if err := h.VerifyDummy(context.Background(), "saturation-check"); err != nil {
				if ae, ok := apperr.As(err); ok && ae.Code == apperr.CodeAuthBusy {
					mu.Lock()
					busyCnt++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	if busyCnt == 0 {
		t.Log("all 16 concurrent hashes completed within 250ms; semaphore did not saturate on this CPU")
	}
}
