package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Session / Store tests
// ---------------------------------------------------------------------------

func TestCreate_ReturnsSession(t *testing.T) {
	s := NewStore(100, 30*time.Second)
	defer s.Close()

	sess, ctx, err := s.Create("1.2.3.4", "ua", 7)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if sess == nil || ctx == nil {
		t.Fatal("Create returned nil session or context")
	}
	if sess.ID == "" {
		t.Error("session ID is empty")
	}
	if sess.Nonce == "" {
		t.Error("session Nonce is empty")
	}
	if sess.State != SessionActive {
		t.Errorf("state = %q, want Active", sess.State)
	}
	if sess.ClientIP != "1.2.3.4" {
		t.Errorf("ClientIP = %q", sess.ClientIP)
	}
}

// TestPoolEpochStamped verifies that PoolEpoch is captured at creation.
func TestPoolEpochStamped(t *testing.T) {
	s := NewStore(100, 30*time.Second)
	defer s.Close()

	const epoch = uint64(42)
	sess, _, err := s.Create("127.0.0.1", "test", epoch)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if sess.PoolEpoch != epoch {
		t.Errorf("PoolEpoch = %d, want %d", sess.PoolEpoch, epoch)
	}
}

// TestPoolEpochDifferentValues ensures that distinct epoch values are preserved.
func TestPoolEpochDifferentValues(t *testing.T) {
	s := NewStore(100, 30*time.Second)
	defer s.Close()

	epochs := []uint64{0, 1, 99, 1<<32 - 1, 1<<64 - 1}
	for _, e := range epochs {
		sess, _, err := s.Create("127.0.0.1", "test", e)
		if err != nil {
			t.Fatalf("Create(epoch=%d): %v", e, err)
		}
		if sess.PoolEpoch != e {
			t.Errorf("epoch=%d: PoolEpoch = %d", e, sess.PoolEpoch)
		}
	}
}

func TestGet_Found(t *testing.T) {
	s := NewStore(100, 30*time.Second)
	defer s.Close()

	sess, _, _ := s.Create("ip", "ua", 1)
	got, err := s.Get(sess.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != sess.ID {
		t.Errorf("Get returned wrong session")
	}
}

func TestGet_NotFound(t *testing.T) {
	s := NewStore(100, 30*time.Second)
	defer s.Close()

	_, err := s.Get("nonexistent-id")
	if err != ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestForceTerminate(t *testing.T) {
	s := NewStore(100, 30*time.Second)
	defer s.Close()

	sess, ctx, _ := s.Create("ip", "ua", 1)
	if err := s.ForceTerminate(sess.ID); err != nil {
		t.Fatalf("ForceTerminate: %v", err)
	}
	// Context should be cancelled.
	select {
	case <-ctx.Done():
	case <-time.After(100 * time.Millisecond):
		t.Error("context was not cancelled after ForceTerminate")
	}
	// Session should no longer be retrievable.
	if _, err := s.Get(sess.ID); err != ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound after terminate, got %v", err)
	}
}

func TestStoreFull(t *testing.T) {
	s := NewStore(2, 30*time.Second)
	defer s.Close()

	s.Create("ip", "ua", 1)
	s.Create("ip", "ua", 1)
	_, _, err := s.Create("ip", "ua", 1)
	if err != ErrStoreFull {
		t.Errorf("expected ErrStoreFull, got %v", err)
	}
}

func TestContextExpiresWithSession(t *testing.T) {
	s := NewStore(100, 50*time.Millisecond)
	defer s.Close()

	_, ctx, err := s.Create("ip", "ua", 1)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(500 * time.Millisecond):
		t.Error("context did not expire within 500ms for 50ms TTL session")
	}
}

// TestCreate_Concurrent verifies the store is safe under concurrent creation.
func TestCreate_Concurrent(t *testing.T) {
	s := NewStore(1000, 30*time.Second)
	defer s.Close()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Create("ip", "ua", uint64(i))
		}()
	}
	wg.Wait()
	if count := len(s.List()); count == 0 {
		t.Error("no sessions created")
	}
}

// ---------------------------------------------------------------------------
// Nonce tests
// ---------------------------------------------------------------------------

func TestNonce_ReserveAndConsume(t *testing.T) {
	ns := NewNonces(30 * time.Second)
	defer ns.Close()

	nonce, err := ns.Reserve("sess-1")
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if len(nonce) != 64 {
		t.Errorf("nonce length = %d, want 64 hex chars", len(nonce))
	}
	if !isHex(nonce) {
		t.Errorf("nonce is not hex: %s", nonce)
	}
	if err := ns.Consume(nonce); err != nil {
		t.Fatalf("Consume: %v", err)
	}
}

// TestNonceReplay verifies that a nonce cannot be consumed twice.
func TestNonceReplay(t *testing.T) {
	ns := NewNonces(30 * time.Second)
	defer ns.Close()

	nonce, _ := ns.Reserve("sess-1")
	if err := ns.Consume(nonce); err != nil {
		t.Fatalf("first Consume failed: %v", err)
	}
	if err := ns.Consume(nonce); err != ErrNonceInvalid {
		t.Errorf("replay: expected ErrNonceInvalid, got %v", err)
	}
}

func TestNonce_Expired(t *testing.T) {
	ns := NewNonces(10 * time.Millisecond)
	defer ns.Close()

	nonce, _ := ns.Reserve("sess-1")
	time.Sleep(50 * time.Millisecond)
	if err := ns.Consume(nonce); err != ErrNonceInvalid {
		t.Errorf("expired nonce: expected ErrNonceInvalid, got %v", err)
	}
}

func TestNonce_InvalidNonce(t *testing.T) {
	ns := NewNonces(30 * time.Second)
	defer ns.Close()

	if err := ns.Consume("not-a-real-nonce"); err != ErrNonceInvalid {
		t.Errorf("expected ErrNonceInvalid, got %v", err)
	}
}

// TestNonce_Concurrent verifies Reserve+Consume is race-free.
func TestNonce_Concurrent(t *testing.T) {
	ns := NewNonces(30 * time.Second)
	defer ns.Close()

	const n = 100
	nonces := make([]string, n)
	for i := range nonces {
		nonces[i], _ = ns.Reserve("sess")
	}

	var wg sync.WaitGroup
	successes := make([]int, n)
	for i := range nonces {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ns.Consume(nonces[i]) == nil {
				successes[i] = 1
			}
		}()
	}
	wg.Wait()

	total := 0
	for _, v := range successes {
		total += v
	}
	if total != n {
		t.Errorf("consumed %d/%d nonces, expected all to succeed exactly once", total, n)
	}
}

// isHex returns true if s contains only lowercase hex characters.
func isHex(s string) bool {
	return !strings.ContainsAny(s, "ghijklmnopqrstuvwxyzGHIJKLMNOPQRSTUVWXYZ+/=")
}
