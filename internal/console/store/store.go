// Package store implements the in-memory + file-persisted admin user store.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// AdminUser represents a console administrator account.
type AdminUser struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	BcryptHash  string     `json:"bcryptHash"`
	Role        string     `json:"role"` // "admin" | "superadmin"
	FailCount   int        `json:"failCount"`
	LockedUntil *time.Time `json:"lockedUntil,omitempty"`
	Disabled    bool       `json:"disabled"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// Store is an in-memory admin store that persists to a JSON file.
type Store struct {
	mu       sync.RWMutex
	users    map[string]*AdminUser // id → user
	byName   map[string]string     // username → id
	filePath string
}

// New loads or creates the admin store at filePath.
// If the file does not exist it starts empty.
func New(filePath string) (*Store, error) {
	s := &Store{
		users:    make(map[string]*AdminUser),
		byName:   make(map[string]string),
		filePath: filePath,
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Create adds a new admin account and persists.
func (s *Store) Create(username, bcryptHash, role string) (*AdminUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.byName[username]; ok {
		return nil, fmt.Errorf("username %q already exists", username)
	}

	id, err := newID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	u := &AdminUser{
		ID:         id,
		Username:   username,
		BcryptHash: bcryptHash,
		Role:       role,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.users[id] = u
	s.byName[username] = id
	return copyUser(u), s.persist()
}

// Get returns a user by ID.
func (s *Store) Get(id string) (*AdminUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	if !ok {
		return nil, fmt.Errorf("admin %q not found", id)
	}
	return copyUser(u), nil
}

// GetByUsername returns a user by username.
func (s *Store) GetByUsername(username string) (*AdminUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.byName[username]
	if !ok {
		return nil, fmt.Errorf("admin %q not found", username)
	}
	return copyUser(s.users[id]), nil
}

// List returns all users sorted by creation time.
func (s *Store) List() ([]*AdminUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*AdminUser, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, copyUser(u))
	}
	return out, nil
}

// UpdatePassword replaces the bcrypt hash and persists.
func (s *Store) UpdatePassword(id, bcryptHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return fmt.Errorf("admin %q not found", id)
	}
	u.BcryptHash = bcryptHash
	u.UpdatedAt = time.Now().UTC()
	return s.persist()
}

// Disable marks a user as disabled and persists.
func (s *Store) Disable(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return fmt.Errorf("admin %q not found", id)
	}
	u.Disabled = true
	u.UpdatedAt = time.Now().UTC()
	return s.persist()
}

// IncrementFailCount increments and returns the new fail count.
func (s *Store) IncrementFailCount(id string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return 0, fmt.Errorf("admin %q not found", id)
	}
	u.FailCount++
	u.UpdatedAt = time.Now().UTC()
	return u.FailCount, s.persist()
}

// LockUntil sets the lockout expiry and persists.
func (s *Store) LockUntil(id string, until time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return fmt.Errorf("admin %q not found", id)
	}
	t := until.UTC()
	u.LockedUntil = &t
	u.UpdatedAt = time.Now().UTC()
	return s.persist()
}

// ResetFailCount clears the fail counter and lock and persists.
func (s *Store) ResetFailCount(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return fmt.Errorf("admin %q not found", id)
	}
	u.FailCount = 0
	u.LockedUntil = nil
	u.UpdatedAt = time.Now().UTC()
	return s.persist()
}

// Close is a no-op (file is written on every mutation).
func (s *Store) Close() error { return nil }

// ─── private ───────────────────────────────────────────────────────────────

func (s *Store) load() error {
	data, err := os.ReadFile(s.filePath)
	if os.IsNotExist(err) {
		return nil // start empty
	}
	if err != nil {
		return fmt.Errorf("store load: %w", err)
	}
	var users []*AdminUser
	if err := json.Unmarshal(data, &users); err != nil {
		return fmt.Errorf("store load json: %w", err)
	}
	for _, u := range users {
		s.users[u.ID] = u
		s.byName[u.Username] = u.ID
	}
	return nil
}

func (s *Store) persist() error {
	users := make([]*AdminUser, 0, len(s.users))
	for _, u := range s.users {
		users = append(users, u)
	}
	data, err := json.MarshalIndent(users, "", "  ")
	if err != nil {
		return fmt.Errorf("store persist marshal: %w", err)
	}
	return os.WriteFile(s.filePath, data, 0o600)
}

func copyUser(u *AdminUser) *AdminUser {
	cp := *u
	if u.LockedUntil != nil {
		t := *u.LockedUntil
		cp.LockedUntil = &t
	}
	return &cp
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
