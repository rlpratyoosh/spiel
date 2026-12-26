package auth

import (
	"container/list"
	"math"
	"net/netip"
	"sync"
	"time"
)

type rateBucket struct {
	ip       netip.Addr
	tokens   float64
	lastSeen time.Time
}

type IPRateLimiter struct {
	mu         sync.Mutex
	ratePerSec float64
	burst      float64
	maxEntries int
	idleTTL    time.Duration
	buckets    map[netip.Addr]*list.Element
	lru        *list.List
}

func NewIPRateLimiter(ratePerMin float64, burst int, maxEntries int, idleTTL time.Duration) *IPRateLimiter {
	if ratePerMin < 0 {
		ratePerMin = 0
	}
	if burst < 0 {
		burst = 0
	}
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	return &IPRateLimiter{
		ratePerSec: ratePerMin / 60.0,
		burst:      float64(burst),
		maxEntries: maxEntries,
		idleTTL:    idleTTL,
		buckets:    make(map[netip.Addr]*list.Element),
		lru:        list.New(),
	}
}

func (l *IPRateLimiter) Allow(ip netip.Addr, now time.Time) (allowed bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.evictIdle(now)

	if elem, ok := l.buckets[ip]; ok {
		b := elem.Value.(*rateBucket)
		elapsed := now.Sub(b.lastSeen).Seconds()
		if elapsed > 0 {
			b.tokens = math.Min(l.burst, b.tokens+elapsed*l.ratePerSec)
		}
		b.lastSeen = now
		l.lru.MoveToFront(elem)

		if b.tokens >= 1.0 {
			b.tokens -= 1.0
			return true, 0
		}
		return false, l.computeRetryAfter(b.tokens)
	}

	for l.lru.Len() >= l.maxEntries {
		oldest := l.lru.Back()
		if oldest == nil {
			break
		}
		b := oldest.Value.(*rateBucket)
		delete(l.buckets, b.ip)
		l.lru.Remove(oldest)
	}

	if l.burst < 1.0 {
		b := &rateBucket{
			ip:       ip,
			tokens:   l.burst,
			lastSeen: now,
		}
		elem := l.lru.PushFront(b)
		l.buckets[ip] = elem
		return false, l.computeRetryAfter(b.tokens)
	}

	b := &rateBucket{
		ip:       ip,
		tokens:   l.burst - 1.0,
		lastSeen: now,
	}
	elem := l.lru.PushFront(b)
	l.buckets[ip] = elem
	return true, 0
}

func (l *IPRateLimiter) evictIdle(now time.Time) {
	if l.idleTTL <= 0 {
		return
	}
	for {
		oldest := l.lru.Back()
		if oldest == nil {
			return
		}
		b := oldest.Value.(*rateBucket)
		if now.Sub(b.lastSeen) <= l.idleTTL {
			return
		}
		delete(l.buckets, b.ip)
		l.lru.Remove(oldest)
	}
}

func (l *IPRateLimiter) computeRetryAfter(tokens float64) time.Duration {
	if l.ratePerSec <= 0 {
		return time.Second
	}
	missing := 1.0 - tokens
	if missing <= 0 {
		return 0
	}
	seconds := missing / l.ratePerSec
	return time.Duration(math.Ceil(seconds * float64(time.Second)))
}
