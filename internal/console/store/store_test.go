package store_test

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/lsdc/lsdc/internal/console/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(filepath.Join(t.TempDir(), "admins.json"))
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return s
}

func TestStore_Create(t *testing.T) {
	s := newStore(t)
	u, err := s.Create("alice", "hash1", "admin")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if u.ID == "" {
		t.Error("expected non-empty ID")
	}
	if u.Username != "alice" {
		t.Errorf("Username = %q, want alice", u.Username)
	}
	if u.Role != "admin" {
		t.Errorf("Role = %q, want admin", u.Role)
	}
	if u.BcryptHash != "hash1" {
		t.Errorf("BcryptHash = %q, want hash1", u.BcryptHash)
	}
	if u.Disabled {
		t.Error("new user should not be disabled")
	}
	if u.CreatedAt.IsZero() {
		t.Error("CreatedAt should be set")
	}
}

func TestStore_Create_DuplicateUsername(t *testing.T) {
	s := newStore(t)
	if _, err := s.Create("alice", "h1", "admin"); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	if _, err := s.Create("alice", "h2", "superadmin"); err == nil {
		t.Fatal("expected error on duplicate username, got nil")
	}
	// Only one user should exist.
	users, _ := s.List()
	if len(users) != 1 {
		t.Errorf("List len = %d, want 1", len(users))
	}
}

func TestStore_Get(t *testing.T) {
	s := newStore(t)
	created, _ := s.Create("bob", "h1", "superadmin")

	got, err := s.Get(created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Username != "bob" {
		t.Errorf("Username = %q, want bob", got.Username)
	}
}

func TestStore_Get_NotFound(t *testing.T) {
	s := newStore(t)
	if _, err := s.Get("nonexistent"); err == nil {
		t.Fatal("expected error for missing ID")
	}
}

func TestStore_GetByUsername(t *testing.T) {
	s := newStore(t)
	created, _ := s.Create("carol", "h1", "admin")

	got, err := s.GetByUsername("carol")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if got.ID != created.ID {
		t.Errorf("ID = %q, want %q", got.ID, created.ID)
	}
}

func TestStore_GetByUsername_NotFound(t *testing.T) {
	s := newStore(t)
	if _, err := s.GetByUsername("nobody"); err == nil {
		t.Fatal("expected error for missing username")
	}
}

func TestStore_List(t *testing.T) {
	s := newStore(t)
	s.Create("u1", "h1", "admin")
	s.Create("u2", "h2", "superadmin")

	users, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("len = %d, want 2", len(users))
	}
}

func TestStore_UpdatePassword(t *testing.T) {
	s := newStore(t)
	u, _ := s.Create("dave", "old_hash", "admin")

	time.Sleep(time.Millisecond) // ensure UpdatedAt advances
	if err := s.UpdatePassword(u.ID, "new_hash"); err != nil {
		t.Fatalf("UpdatePassword: %v", err)
	}

	got, _ := s.Get(u.ID)
	if got.BcryptHash != "new_hash" {
		t.Errorf("BcryptHash = %q, want new_hash", got.BcryptHash)
	}
	if !got.UpdatedAt.After(u.UpdatedAt) {
		t.Error("UpdatedAt should advance after UpdatePassword")
	}
}

func TestStore_Disable(t *testing.T) {
	s := newStore(t)
	u, _ := s.Create("eve", "h1", "admin")

	if err := s.Disable(u.ID); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	got, _ := s.Get(u.ID)
	if !got.Disabled {
		t.Error("Disabled should be true after Disable()")
	}
}

func TestStore_FailCount(t *testing.T) {
	s := newStore(t)
	u, _ := s.Create("frank", "h1", "admin")

	// Increment twice.
	c1, _ := s.IncrementFailCount(u.ID)
	c2, _ := s.IncrementFailCount(u.ID)
	if c1 != 1 || c2 != 2 {
		t.Errorf("counts = %d, %d; want 1, 2", c1, c2)
	}

	// Lock.
	lockTime := time.Now().Add(15 * time.Minute)
	if err := s.LockUntil(u.ID, lockTime); err != nil {
		t.Fatalf("LockUntil: %v", err)
	}
	got, _ := s.Get(u.ID)
	if got.LockedUntil == nil {
		t.Fatal("LockedUntil should be set")
	}
	if !got.LockedUntil.After(time.Now()) {
		t.Error("LockedUntil should be in the future")
	}

	// Reset.
	if err := s.ResetFailCount(u.ID); err != nil {
		t.Fatalf("ResetFailCount: %v", err)
	}
	got, _ = s.Get(u.ID)
	if got.FailCount != 0 {
		t.Errorf("FailCount = %d after reset, want 0", got.FailCount)
	}
	if got.LockedUntil != nil {
		t.Error("LockedUntil should be nil after reset")
	}
}

func TestStore_Persistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "admins.json")

	s1, _ := store.New(path)
	u, _ := s1.Create("persist_user", "h1", "superadmin")
	_ = u

	// Open a second store from the same file.
	s2, err := store.New(path)
	if err != nil {
		t.Fatalf("store.New (reload): %v", err)
	}
	got, err := s2.GetByUsername("persist_user")
	if err != nil {
		t.Fatalf("GetByUsername after reload: %v", err)
	}
	if got.Role != "superadmin" {
		t.Errorf("Role = %q after reload, want superadmin", got.Role)
	}
}

func TestStore_Concurrent(t *testing.T) {
	s := newStore(t)
	// Pre-create a user to update concurrently.
	u, _ := s.Create("shared", "h0", "admin")

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			s.IncrementFailCount(u.ID)
		}(i)
	}
	// Concurrent Creates with unique names.
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			name := "user_" + string(rune('a'+n))
			s.Create(name, "h1", "admin")
		}(i)
	}
	wg.Wait()

	got, _ := s.Get(u.ID)
	if got.FailCount != 20 {
		t.Errorf("FailCount = %d after 20 concurrent increments, want 20", got.FailCount)
	}
}
