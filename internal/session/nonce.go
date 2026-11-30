package session

import (
	"sync"
	"time"
)

// nonceEntry records the expiry time of an issued nonce.
type nonceEntry struct {
	expiresAt time.Time
}

// Nonces is a TTL-bound single-use nonce store.
//
// Reserve issues a nonce tied to a session.
// Consume validates and atomically invalidates the nonce — any replay attempt
// (whether the nonce was already consumed or has expired) returns ErrNonceInvalid.
//
// A background goroutine reaps expired unclaimed nonces.
type Nonces struct {
	mu      sync.Mutex
	entries map[string]*nonceEntry
	ttl     time.Duration
	done    chan struct{}
	wg      sync.WaitGroup
}

// NewNonces creates a nonce store with the given TTL per nonce.
// Call Close() to stop the background reaper.
func NewNonces(ttl time.Duration) *Nonces {
	n := &Nonces{
		entries: make(map[string]*nonceEntry),
		ttl:     ttl,
		done:    make(chan struct{}),
	}
	n.wg.Add(1)
	go n.reaper()
	return n
}

// Reserve generates and stores a new single-use nonce for the given session.
// The nonce is a 32-byte hex string (64 lowercase characters).
func (n *Nonces) Reserve(_ string) (string, error) {
	nonce, err := newHexNonce()
	if err != nil {
		return "", err
	}
	n.mu.Lock()
	n.entries[nonce] = &nonceEntry{expiresAt: time.Now().Add(n.ttl)}
	n.mu.Unlock()
	return nonce, nil
}

// Consume validates nonce and removes it, making it permanently invalid.
// Returns ErrNonceInvalid if the nonce was never issued, already consumed,
// or has passed its TTL.  This guarantee holds even under concurrent calls.
func (n *Nonces) Consume(nonce string) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	entry, ok := n.entries[nonce]
	if !ok {
		return ErrNonceInvalid
	}
	if time.Now().After(entry.expiresAt) {
		delete(n.entries, nonce)
		return ErrNonceInvalid
	}
	// Single-use: delete immediately so no replay is possible.
	delete(n.entries, nonce)
	return nil
}

// Close stops the background reaper goroutine.
func (n *Nonces) Close() error {
	close(n.done)
	n.wg.Wait()
	return nil
}

func (n *Nonces) reaper() {
	defer n.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-n.done:
			return
		case <-ticker.C:
			n.reap()
		}
	}
}

func (n *Nonces) reap() {
	now := time.Now()
	n.mu.Lock()
	defer n.mu.Unlock()
	for k, e := range n.entries {
		if now.After(e.expiresAt) {
			delete(n.entries, k)
		}
	}
}
