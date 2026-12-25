package tcp

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"sync"
)

type ProgressEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int32  `json:"chapter"`
	Version int64  `json:"version"`
}

type Client struct {
	UserID   int64
	Username string
	Conn     net.Conn
	Encoder  *json.Encoder
	mu       sync.Mutex
}

type Hub struct {
	mu      sync.RWMutex
	clients map[int64][]*Client // userID -> list of connections
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[int64][]*Client),
	}
}

func (h *Hub) HandleConnection(conn net.Conn) {
	defer conn.Close()

	// The client sends the first line for authentication: {"user_id":1,"username":"alice"}
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		return
	}
	var authMsg struct {
		UserID   int64  `json:"user_id"`
		Username string `json:"username"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &authMsg); err != nil || authMsg.UserID == 0 {
		log.Printf("TCP auth failed: %v", err)
		return
	}

	client := &Client{
		UserID:   authMsg.UserID,
		Username: authMsg.Username,
		Conn:     conn,
		Encoder:  json.NewEncoder(conn),
	}

	h.mu.Lock()
	h.clients[authMsg.UserID] = append(h.clients[authMsg.UserID], client)
	h.mu.Unlock()

	log.Printf("TCP client connected: user_id=%d username=%s", authMsg.UserID, authMsg.Username)

	// Keep the connection open until the client disconnects
	buf := make([]byte, 1024)
	for {
		if _, err := conn.Read(buf); err != nil {
			break
		}
	}

	// Cleanup
	h.mu.Lock()
	list := h.clients[authMsg.UserID]
	for i, c := range list {
		if c == client {
			h.clients[authMsg.UserID] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(h.clients[authMsg.UserID]) == 0 {
		delete(h.clients, authMsg.UserID)
	}
	h.mu.Unlock()
	log.Printf("TCP client disconnected: user_id=%d", authMsg.UserID)
}

func (h *Hub) BroadcastToUser(userID int64, event ProgressEvent, excludeConn net.Conn) {
	h.mu.RLock()
	clients := h.clients[userID]
	h.mu.RUnlock()

	for _, c := range clients {
		if c.Conn == excludeConn {
			continue
		}
		c.mu.Lock()
		err := c.Encoder.Encode(event)
		c.mu.Unlock()
		if err != nil {
			log.Printf("TCP send error to user %d: %v", userID, err)
		}
	}
}