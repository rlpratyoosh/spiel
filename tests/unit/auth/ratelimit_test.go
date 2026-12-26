package auth_test

import (
	"testing"
	"time"

	"net/netip"
	"spiel/internal/auth"
)

func TestIPRateLimiter_BurstAndRefill(t *testing.T) {
	lim := auth.NewIPRateLimiter(10, 10, 10000, 15*time.Minute)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ip := netip.MustParseAddr("192.0.2.1")

	for i := range 10 {
		ok, _ := lim.Allow(ip, base)
		if !ok {
			t.Fatalf("request %d within burst should be allowed", i+1)
		}
	}

	ok, retryAfter := lim.Allow(ip, base)
	if ok || retryAfter <= 0 {
		t.Fatalf("11th request = (%v, %v), want (false, >0)", ok, retryAfter)
	}

	// At 10/min, 1 token refills every 6 seconds.
	ok, _ = lim.Allow(ip, base.Add(6*time.Second))
	if !ok {
		t.Fatal("expected 1 refilled token after 6s at 10/min")
	}
}

func TestIPRateLimiter_IdleEvictionAndLRU(t *testing.T) {
	lim := auth.NewIPRateLimiter(10, 10, 2, 15*time.Minute)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ip1 := netip.MustParseAddr("10.0.0.1")
	ip2 := netip.MustParseAddr("10.0.0.2")
	ip3 := netip.MustParseAddr("10.0.0.3")
	ip9 := netip.MustParseAddr("10.0.0.9")

	// Exhaust IP 1, touch IP 2 (so IP 1 is LRU).
	for range 10 {
		lim.Allow(ip1, base)
	}
	lim.Allow(ip2, base.Add(time.Second))
	// Adding IP 3 at capacity 2 should evict LRU (10.0.0.1).
	lim.Allow(ip3, base.Add(2*time.Second))

	// 10.0.0.1 was evicted, so it gets a fresh burst.
	ok, _ := lim.Allow(ip1, base.Add(3*time.Second))
	if !ok {
		t.Fatal("expected evicted LRU IP to receive fresh burst")
	}

	// Idle eviction past 15m.
	for range 10 {
		lim.Allow(ip9, base.Add(10*time.Second))
	}
	ok, _ = lim.Allow(ip9, base.Add(16*time.Minute))
	if !ok {
		t.Fatal("expected idle IP past 15m to be evicted and allowed again")
	}
}
