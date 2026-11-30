// Package ws implements the WebSocket broadcaster for the admin console.
package ws

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lsdc/lsdc/internal/console/auth"
)

const clientBufSize = 256

var upgrader = websocket.Upgrader{
	HandshakeTimeout: 10 * time.Second,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		return origin == "http://"+r.Host || origin == "https://"+r.Host
	},
}

type client struct {
	send chan []byte
	conn *websocket.Conn
}

// Broadcaster fans out JSON messages to all connected WebSocket clients.
type Broadcaster struct {
	authHandler *auth.Handler
	mu          sync.RWMutex
	clients     map[*client]struct{}
	done        chan struct{}
	once        sync.Once
}

// New creates a Broadcaster.
func New(h *auth.Handler) *Broadcaster {
	return &Broadcaster{
		authHandler: h,
		clients:     make(map[*client]struct{}),
		done:        make(chan struct{}),
	}
}

// ServeWS handles GET /console/ws upgrade requests (session required).
func (b *Broadcaster) ServeWS(w http.ResponseWriter, r *http.Request) {
	if auth.SessionFromContext(r.Context()) == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &client{send: make(chan []byte, clientBufSize), conn: conn}
	b.mu.Lock()
	b.clients[c] = struct{}{}
	b.mu.Unlock()
	go b.writeLoop(c)
	go b.readLoop(c)
}

// Broadcast encodes msg as JSON and sends it to all clients (drop-on-full).
func (b *Broadcaster) Broadcast(msg any) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for c := range b.clients {
		select {
		case c.send <- data:
		default:
			select {
			case <-c.send:
			default:
			}
			select {
			case c.send <- data:
			default:
			}
		}
	}
}

// Stop shuts down all connections.
func (b *Broadcaster) Stop() {
	b.once.Do(func() {
		close(b.done)
		b.mu.Lock()
		for c := range b.clients {
			c.conn.Close()
		}
		b.clients = make(map[*client]struct{})
		b.mu.Unlock()
	})
}

func (b *Broadcaster) writeLoop(c *client) {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.conn.Close()
		b.remove(c)
	}()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-b.done:
			return
		}
	}
}

func (b *Broadcaster) readLoop(c *client) {
	defer func() {
		c.conn.Close()
		b.remove(c)
	}()
	c.conn.SetReadLimit(512)
	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			break
		}
	}
}

func (b *Broadcaster) remove(c *client) {
	b.mu.Lock()
	if _, ok := b.clients[c]; ok {
		delete(b.clients, c)
		close(c.send)
	}
	b.mu.Unlock()
}
