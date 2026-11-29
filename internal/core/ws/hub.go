package ws

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/sindinyellow/sealo/internal/model"
)

// Event represents a typed realtime WebSocket frame pushed to browser workspaces.
type Event struct {
	Type      string `json:"type"`
	Timestamp int64  `json:"ts"`
	Payload   any    `json:"payload"`
}

type clientConn struct {
	userID uint
	role   string
	conn   *websocket.Conn
	send   chan []byte
}

// Hub coordinates realtime WebSocket streams across Admin and Agent seats.
type Hub struct {
	mu            sync.RWMutex
	clients       map[*clientConn]struct{}
	originChecker func(*http.Request) bool
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[*clientConn]struct{}),
	}
}

// SetOriginChecker sets a custom WebSocket origin validation callback.
func (h *Hub) SetOriginChecker(fn func(*http.Request) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.originChecker = fn
}

func defaultWSOriginAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if r.Host != "" && strings.EqualFold(u.Host, r.Host) {
		return true
	}
	hostname := strings.ToLower(u.Hostname())
	return hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1"
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request, user *model.User) {
	h.mu.RLock()
	checker := h.originChecker
	h.mu.RUnlock()
	if checker == nil {
		checker = defaultWSOriginAllowed
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin:     checker,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	c := &clientConn{
		userID: user.ID,
		role:   user.Role,
		conn:   conn,
		send:   make(chan []byte, 256),
	}

	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()

	// Send initial connected handshake
	welcome, _ := json.Marshal(Event{
		Type:      "ws.connected",
		Timestamp: time.Now().UnixMilli(),
		Payload:   map[string]any{"user_id": user.ID, "role": user.Role},
	})
	c.send <- welcome

	go h.writePump(c)
	go h.readPump(c)
}

func (h *Hub) remove(c *clientConn) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
	h.mu.Unlock()
	_ = c.conn.Close()
}

func (h *Hub) readPump(c *clientConn) {
	defer h.remove(c)
	c.conn.SetReadLimit(16 * 1024)
	_ = c.conn.SetReadDeadline(time.Now().Add(75 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		return nil
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			break
		}
	}
}

func (h *Hub) writePump(c *clientConn) {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// BroadcastAdmins pushes critical risk alerts & device status updates to all online Admins.
func (h *Hub) BroadcastAdmins(eventType string, payload any) {
	raw, err := json.Marshal(Event{
		Type:      eventType,
		Timestamp: time.Now().UnixMilli(),
		Payload:   payload,
	})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.role == model.RoleAdmin {
			select {
			case c.send <- raw:
			default:
			}
		}
	}
}

// SendToUser pushes an event to a specific user (and optionally all Admins).
func (h *Hub) SendToUser(userID uint, includeAdmins bool, eventType string, payload any) {
	h.SendToUsers([]uint{userID}, includeAdmins, eventType, payload)
}

// SendToUsers pushes an event to a deduplicated set of users (and optionally all Admins).
func (h *Hub) SendToUsers(userIDs []uint, includeAdmins bool, eventType string, payload any) {
	raw, err := json.Marshal(Event{
		Type:      eventType,
		Timestamp: time.Now().UnixMilli(),
		Payload:   payload,
	})
	if err != nil {
		return
	}
	targetSet := make(map[uint]struct{}, len(userIDs))
	for _, uid := range userIDs {
		if uid != 0 {
			targetSet[uid] = struct{}{}
		}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		_, matchUser := targetSet[c.userID]
		if matchUser || (includeAdmins && c.role == model.RoleAdmin) {
			select {
			case c.send <- raw:
			default:
			}
		}
	}
}

// SendRoleAware pushes role-tailored payloads to a deduplicated set of non-admin users (when agentPayload != nil)
// and optionally all Admins (when adminPayload != nil). Passing nil omits that audience completely.
func (h *Hub) SendRoleAware(userIDs []uint, includeAdmins bool, eventType string, adminPayload any, agentPayload any) {
	nowMs := time.Now().UnixMilli()
	var adminRaw []byte
	if includeAdmins && adminPayload != nil {
		if raw, err := json.Marshal(Event{
			Type:      eventType,
			Timestamp: nowMs,
			Payload:   adminPayload,
		}); err == nil {
			adminRaw = raw
		}
	}
	var agentRaw []byte
	if agentPayload != nil {
		if raw, err := json.Marshal(Event{
			Type:      eventType,
			Timestamp: nowMs,
			Payload:   agentPayload,
		}); err == nil {
			agentRaw = raw
		}
	}
	if adminRaw == nil && agentRaw == nil {
		return
	}

	targetSet := make(map[uint]struct{}, len(userIDs))
	for _, uid := range userIDs {
		if uid != 0 {
			targetSet[uid] = struct{}{}
		}
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if c.role == model.RoleAdmin {
			if includeAdmins && adminRaw != nil {
				select {
				case c.send <- adminRaw:
				default:
				}
			}
			continue
		}
		if _, matchUser := targetSet[c.userID]; matchUser && agentRaw != nil {
			select {
			case c.send <- agentRaw:
			default:
			}
		}
	}
}

// BroadcastRoleAware broadcasts role-tailored payloads to all connected Admins and Agents.
// Passing nil for agentPayload sends only to Admins.
func (h *Hub) BroadcastRoleAware(eventType string, adminPayload any, agentPayload any) {
	nowMs := time.Now().UnixMilli()
	var adminRaw []byte
	if adminPayload != nil {
		if raw, err := json.Marshal(Event{
			Type:      eventType,
			Timestamp: nowMs,
			Payload:   adminPayload,
		}); err == nil {
			adminRaw = raw
		}
	}
	var agentRaw []byte
	if agentPayload != nil {
		if raw, err := json.Marshal(Event{
			Type:      eventType,
			Timestamp: nowMs,
			Payload:   agentPayload,
		}); err == nil {
			agentRaw = raw
		}
	}
	if adminRaw == nil && agentRaw == nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		raw := agentRaw
		if c.role == model.RoleAdmin {
			raw = adminRaw
		}
		if raw == nil {
			continue
		}
		select {
		case c.send <- raw:
		default:
		}
	}
}

// BroadcastAll pushes a global workspace event (such as dictionary updates) to all connected seats.
func (h *Hub) BroadcastAll(eventType string, payload any) {
	raw, err := json.Marshal(Event{
		Type:      eventType,
		Timestamp: time.Now().UnixMilli(),
		Payload:   payload,
	})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.send <- raw:
		default:
		}
	}
}
