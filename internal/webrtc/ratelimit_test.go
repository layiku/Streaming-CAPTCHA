package webrtc

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimiter_Allow(t *testing.T) {
	rl := NewRateLimiter(3, time.Minute)

	// First 3 requests must be allowed.
	for i := 0; i < 3; i++ {
		if !rl.Allow("key") {
			t.Fatalf("request %d: expected allowed, got denied", i+1)
		}
	}
	// 4th must be denied.
	if rl.Allow("key") {
		t.Fatal("4th request: expected denied, got allowed")
	}
}

func TestRateLimiter_WindowExpiry(t *testing.T) {
	// Short window so we don't have to wait long.
	rl := NewRateLimiter(2, 50*time.Millisecond)

	if !rl.Allow("key") || !rl.Allow("key") {
		t.Fatal("first two requests should be allowed")
	}
	if rl.Allow("key") {
		t.Fatal("3rd request before expiry should be denied")
	}

	time.Sleep(60 * time.Millisecond) // let the window expire

	if !rl.Allow("key") {
		t.Fatal("request after window expiry should be allowed")
	}
}

func TestRateLimiter_DifferentKeys(t *testing.T) {
	rl := NewRateLimiter(1, time.Minute)

	if !rl.Allow("a") {
		t.Fatal("key a first request should be allowed")
	}
	// Exhausting key a must not affect key b.
	if rl.Allow("a") {
		t.Fatal("key a second request should be denied")
	}
	if !rl.Allow("b") {
		t.Fatal("key b first request should be allowed (independent of a)")
	}
}

func TestRateLimiter_ZeroLimit(t *testing.T) {
	rl := NewRateLimiter(0, time.Minute)
	if rl.Allow("key") {
		t.Fatal("limit=0 should always deny")
	}
}

func TestRateLimiter_Concurrent(t *testing.T) {
	const limit = 10
	rl := NewRateLimiter(limit, time.Minute)

	var (
		allowed atomic.Int64
		wg      sync.WaitGroup
	)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rl.Allow("shared") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := int(allowed.Load()); got != limit {
		t.Errorf("allowed = %d, want exactly %d", got, limit)
	}
}
