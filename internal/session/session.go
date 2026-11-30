// Package session manages CAPTCHA session lifecycle and single-use nonces.
package session

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// Sentinel errors.
var (
	ErrSessionNotFound   = errors.New("session: not found")
	ErrSessionExpired    = errors.New("session: expired")
	ErrSessionTerminated = errors.New("session: already terminated")
	ErrStoreFull         = errors.New("session: store is at capacity")
	ErrNonceInvalid      = errors.New("session: nonce invalid, expired, or already consumed")
)

// SessionState represents the lifecycle state of a session.
type SessionState string

const (
	SessionActive     SessionState = "active"
	SessionCompleted  SessionState = "completed"
	SessionTerminated SessionState = "terminated"
)

// Session holds the state for one active CAPTCHA challenge.
type Session struct {
	ID           string
	PoolEpoch    uint64        // epoch captured at creation — immutable
	Nonce        string        // base64url-encoded 32-byte value, single-use
	ClientIP     string
	UserAgent    string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	State        SessionState
	CurrentFrame atomic.Uint32 // latest frame index pushed to the client
}

// newID returns a crypto-random UUID v4 string.
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("session: generate ID: %w", err)
	}
	// Set version (4) and variant (RFC 4122) bits.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%12x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// newNonce returns a crypto-random 32-byte nonce encoded as base64url (no padding).
func newNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("session: generate nonce: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// newHexNonce returns a crypto-random 32-byte nonce as a lowercase hex string.
// Used internally by NonceStore.
func newHexNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("session: generate nonce: %w", err)
	}
	return hex.EncodeToString(b), nil
}
