package session

import (
	"context"
	"sync"
	"time"
)

// entry pairs a Session with the cancel function for its context.
type entry struct {
	session *Session
	cancel  context.CancelFunc
}

// Store is a thread-safe, TTL-bound session store.
// A background goroutine reaps expired sessions every reaperInterval.
type Store struct {
	mu          sync.RWMutex
	sessions    map[string]*entry
	maxSessions int
	ttl         time.Duration
	done        chan struct{}
	wg          sync.WaitGroup
}

const reaperInterval = 5 * time.Second

// NewStore creates a Store that holds at most maxSessions active sessions,
// each expiring after ttl.  Call Close() to stop the background reaper.
func NewStore(maxSessions int, ttl time.Duration) *Store {
	s := &Store{
		sessions:    make(map[string]*entry),
		maxSessions: maxSessions,
		ttl:         ttl,
		done:        make(chan struct{}),
	}
	s.wg.Add(1)
	go s.reaper()
	return s
}

// Create adds a new session.  poolEpoch MUST be the current HotColdPool epoch;
// it is stamped onto the session at creation and never changes.
// Returns the session and a Context that is cancelled when the session expires
// or is terminated.
func (s *Store) Create(clientIP, userAgent string, poolEpoch uint64) (*Session, context.Context, error) {
	id, err := newID()
	if err != nil {
		return nil, nil, err
	}
	nonce, err := newNonce()
	if err != nil {
		return nil, nil, err
	}

	now := time.Now()
	sess := &Session{
		ID:        id,
		PoolEpoch: poolEpoch,
		Nonce:     nonce,
		ClientIP:  clientIP,
		UserAgent: userAgent,
		CreatedAt: now,
		ExpiresAt: now.Add(s.ttl),
		State:     SessionActive,
	}

	ctx, cancel := context.WithDeadline(context.Background(), sess.ExpiresAt)

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.sessions) >= s.maxSessions {
		cancel()
		return nil, nil, ErrStoreFull
	}
	s.sessions[id] = &entry{session: sess, cancel: cancel}
	return sess, ctx, nil
}

// Get returns the session with the given ID.
// Returns ErrSessionNotFound if the ID is unknown.
func (s *Store) Get(id string) (*Session, error) {
	s.mu.RLock()
	e, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrSessionNotFound
	}
	return e.session, nil
}

// List returns a snapshot of all sessions (any state).
func (s *Store) List() []*Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Session, 0, len(s.sessions))
	for _, e := range s.sessions {
		out = append(out, e.session)
	}
	return out
}

// ForceTerminate cancels the session context and marks the session Terminated.
// Returns ErrSessionNotFound if unknown.
func (s *Store) ForceTerminate(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.sessions[id]
	if !ok {
		return ErrSessionNotFound
	}
	e.session.State = SessionTerminated
	e.cancel()
	delete(s.sessions, id)
	return nil
}

// Close stops the background reaper and terminates all live sessions.
func (s *Store) Close() error {
	close(s.done)
	s.wg.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.sessions {
		e.cancel()
	}
	s.sessions = make(map[string]*entry)
	return nil
}

// reaper runs in the background and removes expired sessions.
func (s *Store) reaper() {
	defer s.wg.Done()
	ticker := time.NewTicker(reaperInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			s.reap()
		}
	}
}

func (s *Store) reap() {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, e := range s.sessions {
		if now.After(e.session.ExpiresAt) {
			e.cancel()
			delete(s.sessions, id)
		}
	}
}
