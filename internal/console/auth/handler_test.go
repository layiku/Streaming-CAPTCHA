package auth_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lsdc/lsdc/internal/console/audit"
	"github.com/lsdc/lsdc/internal/console/auth"
	"github.com/lsdc/lsdc/internal/console/store"
	"golang.org/x/crypto/bcrypt"
)

// TestBcryptCost verifies that HashPassword uses cost >= 12 (G10-9).
func TestBcryptCost(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "admins.json"))
	if err != nil {
		t.Fatal(err)
	}
	al, err := audit.New(filepath.Join(dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer al.Close()
	defer os.Remove(filepath.Join(dir, "admins.json"))

	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = byte(i + 1)
	}
	h := auth.New(st, al, secret, 12, true)

	hash, err := h.HashPassword("hunter2")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		t.Fatalf("bcrypt.Cost: %v", err)
	}
	if cost < 12 {
		t.Errorf("bcrypt cost = %d, want >= 12", cost)
	}
}

// TestBcryptCostEnv verifies that cost 13 is accepted and reflected.
func TestBcryptCostEnv(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "admins.json"))
	if err != nil {
		t.Fatal(err)
	}
	al, err := audit.New(filepath.Join(dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer al.Close()

	secret := make([]byte, 32)
	h := auth.New(st, al, secret, 13, true)
	if h.BcryptCost() != 13 {
		t.Errorf("cost = %d, want 13", h.BcryptCost())
	}
}

// TestBcryptCostMinimum verifies cost < 12 is clamped to 12.
func TestBcryptCostMinimum(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "admins.json"))
	if err != nil {
		t.Fatal(err)
	}
	al, err := audit.New(filepath.Join(dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer al.Close()

	secret := make([]byte, 32)
	h := auth.New(st, al, secret, 8, true) // 8 < 12, must be clamped
	if h.BcryptCost() < 12 {
		t.Errorf("cost = %d, want >= 12 after clamp", h.BcryptCost())
	}
}
