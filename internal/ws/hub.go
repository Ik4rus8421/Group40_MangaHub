package ws

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/gorilla/websocket"
)

type ChatMessage struct {
	Type string `json:"type"`
	Room string `json:"room"`
	Text string `json:"text"`
	User string `json:"user,omitempty"`
}

type Client struct {
	UserID   int64
	Username string
	Room     string
	Conn     *websocket.Conn
	Send     chan []byte
}

type Hub struct {
	mu      sync.RWMutex
	rooms   map[string]map[*Client]bool
	clients map[*Client]bool
}

func NewHub() *Hub {
	return &Hub{
		rooms:   make(map[string]map[*Client]bool),
		clients: make(map[*Client]bool),
	}
}

func (h *Hub) Register(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = true
	if c.Room != "" {
		if h.rooms[c.Room] == nil {
			h.rooms[c.Room] = make(map[*Client]bool)
		}
		h.rooms[c.Room][c] = true
	}
}

func (h *Hub) Unregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.Send)
	}
	if c.Room != "" && h.rooms[c.Room] != nil {
		delete(h.rooms[c.Room], c)
		if len(h.rooms[c.Room]) == 0 {
			delete(h.rooms, c.Room)
		}
	}
}

func (h *Hub) JoinRoom(c *Client, room string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c.Room == room {
		return
	}
	// Leave the previous room
	if c.Room != "" && h.rooms[c.Room] != nil {
		delete(h.rooms[c.Room], c)
		if len(h.rooms[c.Room]) == 0 {
			delete(h.rooms, c.Room)
		}
	}
	c.Room = room
	if h.rooms[room] == nil {
		h.rooms[room] = make(map[*Client]bool)
	}
	h.rooms[room][c] = true
}

func (h *Hub) BroadcastToRoom(room string, msg ChatMessage) {
	payload, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.mu.RLock()
	clients := h.rooms[room]
	h.mu.RUnlock()

	for c := range clients {
		select {
		case c.Send <- payload:
		default:
			// Client is slow, skip
		}
	}
}

func (h *Hub) ReadPump(c *Client) {
	defer func() {
		h.Unregister(c)
		c.Conn.Close()
	}()
	for {
		_, data, err := c.Conn.ReadMessage()
		if err != nil {
			break
		}
		var msg ChatMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		// If it's a join packet: only join the room, do not broadcast
		if msg.Type == "join" {
			if msg.Room != "" {
				h.JoinRoom(c, msg.Room)
			}
			continue
		}

		if msg.Room != "" && msg.Room != c.Room {
			h.JoinRoom(c, msg.Room)
		}
		msg.User = c.Username
		h.BroadcastToRoom(c.Room, msg)
	}
}

func (h *Hub) WritePump(c *Client) {
	defer c.Conn.Close()
	for msg := range c.Send {
		if err := c.Conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			log.Printf("WS write error: %v", err)
			return
		}
	}
}