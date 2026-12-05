package server

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// The classroom is on a trusted LAN; the student shell connects from an
	// arbitrary IP, so origin checking cannot be same-origin.
	CheckOrigin: func(*http.Request) bool { return true },
}

type wsClient struct {
	conn      *websocket.Conn
	send      chan []byte
	presence  chan []byte
	pointer   chan []byte
	ip        string
	reception classroomReception
}

type classroomReception struct {
	Revision   int64     `json:"revision"`
	ReceivedAt time.Time `json:"receivedAt"`
}

type hub struct {
	mu      sync.Mutex
	clients map[*wsClient]bool
}

func newHub() *hub {
	return &hub{clients: make(map[*wsClient]bool)}
}

func (h *hub) register(c *wsClient) {
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
}

func (h *hub) unregister(c *wsClient) {
	h.mu.Lock()
	if h.clients[c] {
		delete(h.clients, c)
		close(c.send)
	}
	h.mu.Unlock()
}

// broadcast enqueues a JSON text message on every client. Slow clients are
// dropped rather than blocking the publisher.
func (h *hub) broadcast(data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- data:
		default:
			// Reconnect from a full snapshot instead of silently losing events.
			_ = c.conn.Close()
		}
	}
}

// Presence is replaceable. Keep only the latest editor state per client
// without using space in the queue for lesson and code updates.
func (h *hub) broadcastPresence(data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		replaceLatest(c.presence, data)
	}
}

func (h *hub) broadcastPagePointer(data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		replaceLatest(c.pointer, data)
	}
}

// Publishers hold the hub lock, so only the writer can pull from the queue.
func replaceLatest(queue chan []byte, data []byte) {
	select {
	case <-queue:
	default:
	}
	queue <- data
}

func (h *hub) acknowledge(c *wsClient, revision int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if revision >= c.reception.Revision {
		c.reception = classroomReception{Revision: revision, ReceivedAt: time.Now()}
	}
}

// onlineIPs returns the most recent classroom acknowledgement for each online IP.
func (h *hub) onlineIPs() map[string]classroomReception {
	h.mu.Lock()
	defer h.mu.Unlock()
	ips := make(map[string]classroomReception, len(h.clients))
	for c := range h.clients {
		if previous, exists := ips[c.ip]; !exists || c.reception.ReceivedAt.After(previous.ReceivedAt) {
			ips[c.ip] = c.reception
		}
	}
	return ips
}

// clientCount returns the number of connected clients (test helper).
func (h *hub) clientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	client := &wsClient{
		conn:     conn,
		send:     make(chan []byte, 8),
		presence: make(chan []byte, 1),
		pointer:  make(chan []byte, 1),
		ip:       clientIP(r),
	}
	s.mu.Lock()
	message := s.classroomStateLocked()
	message["type"] = "hello"
	hello, _ := json.Marshal(message)
	s.hub.register(client)
	s.mu.Unlock()
	defer s.hub.unregister(client)

	go client.writePump(hello)
	client.readPump(s)
}

func (c *wsClient) readPump(s *Server) {
	defer func() { _ = c.conn.Close() }()
	c.conn.SetReadLimit(4096)
	_ = c.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	})
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg struct {
			Type        string `json:"type"`
			ClassroomID string `json:"classroomId"`
			Revision    int64  `json:"revision"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "ping":
			select {
			case c.send <- []byte(`{"type":"pong"}`):
			default:
			}
		case "received":
			s.mu.Lock()
			if msg.ClassroomID == s.classroomID && s.published != nil && msg.Revision == s.published.Revision {
				s.hub.acknowledge(c, msg.Revision)
			}
			s.mu.Unlock()
		}
	}
}

func (c *wsClient) writePump(hello []byte) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	defer func() { _ = c.conn.Close() }()
	if err := c.writeText(hello); err != nil {
		return
	}
	for {
		var data []byte
		select {
		case message, ok := <-c.send:
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			data = message
		case data = <-c.presence:
		case data = <-c.pointer:
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
			continue
		}
		if err := c.writeText(data); err != nil {
			return
		}
	}
}

func (c *wsClient) writeText(data []byte) error {
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.conn.WriteMessage(websocket.TextMessage, data)
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	return strings.Trim(host, "[]")
}
