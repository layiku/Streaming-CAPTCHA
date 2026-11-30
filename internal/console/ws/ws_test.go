package ws_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gorillaws "github.com/gorilla/websocket"
	"github.com/lsdc/lsdc/internal/console/audit"
	"github.com/lsdc/lsdc/internal/console/auth"
	"github.com/lsdc/lsdc/internal/console/store"
	"github.com/lsdc/lsdc/internal/console/ws"
)

// newBroadcaster builds a Broadcaster backed by real (temp) auth/store/audit.
func newBroadcaster(t *testing.T) *ws.Broadcaster {
	t.Helper()
	dir := t.TempDir()
	st, _ := store.New(filepath.Join(dir, "admins.json"))
	al, _ := audit.New(filepath.Join(dir, "audit.log"))
	t.Cleanup(func() { al.Close() })
	secret := []byte("test-secret-must-be-32-bytes-long!!")
	ah := auth.New(st, al, secret, 12, true)
	return ws.New(ah)
}

// testSession returns a fake ConsoleSession for injection.
func testSession() *auth.ConsoleSession {
	return &auth.ConsoleSession{
		Token:     "tok",
		UserID:    "uid1",
		Username:  "testadmin",
		Role:      "admin",
		CSRFToken: "csrf",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(30 * time.Minute),
	}
}

// serveWithSession wraps b.ServeWS injecting a session so the upgrade succeeds.
func serveWithSession(b *ws.Broadcaster) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(auth.WithSession(r.Context(), testSession()))
		b.ServeWS(w, r)
	}
}

// dial opens a gorilla WS connection to srv at path.
func dial(t *testing.T, srv *httptest.Server, path string) *gorillaws.Conn {
	t.Helper()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + path
	conn, _, err := gorillaws.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", u, err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestBroadcaster_NoClients(t *testing.T) {
	b := newBroadcaster(t)
	// Must not block or panic with zero clients.
	done := make(chan struct{})
	go func() {
		b.Broadcast(map[string]string{"type": "ping"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Broadcast blocked with no clients")
	}
}

func TestBroadcaster_DeliverToClient(t *testing.T) {
	b := newBroadcaster(t)
	srv := httptest.NewServer(serveWithSession(b))
	t.Cleanup(srv.Close)

	conn := dial(t, srv, "/")

	// Allow the server goroutines to start.
	time.Sleep(20 * time.Millisecond)

	b.Broadcast(map[string]string{"type": "hello", "value": "world"})

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	var msg map[string]string
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if msg["type"] != "hello" || msg["value"] != "world" {
		t.Errorf("msg = %v; want {type:hello value:world}", msg)
	}
}

func TestBroadcaster_MultipleClients(t *testing.T) {
	b := newBroadcaster(t)
	srv := httptest.NewServer(serveWithSession(b))
	t.Cleanup(srv.Close)

	conns := make([]*gorillaws.Conn, 3)
	for i := range conns {
		conns[i] = dial(t, srv, "/")
	}

	time.Sleep(30 * time.Millisecond)

	b.Broadcast(map[string]string{"type": "multicast"})

	for i, conn := range conns {
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("client %d ReadMessage: %v", i, err)
		}
		var msg map[string]string
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatalf("client %d unmarshal: %v", i, err)
		}
		if msg["type"] != "multicast" {
			t.Errorf("client %d: type = %q, want multicast", i, msg["type"])
		}
	}
}

func TestBroadcaster_ServeWS_NoSession(t *testing.T) {
	b := newBroadcaster(t)
	// Serve without injecting a session — should return 401.
	srv := httptest.NewServer(http.HandlerFunc(b.ServeWS))
	t.Cleanup(srv.Close)

	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/"
	_, resp, err := gorillaws.DefaultDialer.Dial(u, nil)
	if err == nil {
		t.Fatal("expected dial to fail (server returns 401)")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestBroadcaster_SlowClient_DoesNotBlock(t *testing.T) {
	b := newBroadcaster(t)
	srv := httptest.NewServer(serveWithSession(b))
	t.Cleanup(srv.Close)

	// Connect but never read — simulates a slow/stuck client.
	_ = dial(t, srv, "/")
	time.Sleep(20 * time.Millisecond)

	// Flood the channel beyond its buffer (256).
	done := make(chan struct{})
	go func() {
		for i := 0; i < 300; i++ {
			b.Broadcast(map[string]int{"i": i})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast blocked on slow client")
	}
}
