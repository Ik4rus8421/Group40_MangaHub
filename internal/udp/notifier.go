package udp

import (
	"encoding/json"
	"log"
	"net"
	"sync"
)

type NewChapterEvent struct {
	Type    string `json:"type"`
	MangaID string `json:"manga_id"`
	Chapter int32  `json:"chapter"`
}

type Notifier struct {
	mu          sync.RWMutex
	subscribers map[string]*net.UDPAddr // key: "userID:mangaID" or "userID:*"
}

func NewNotifier() *Notifier {
	return &Notifier{
		subscribers: make(map[string]*net.UDPAddr),
	}
}

func (n *Notifier) HandlePacket(packet []byte, addr *net.UDPAddr) {
	var msg struct {
		Type    string `json:"type"`
		MangaID string `json:"manga_id"`
		UserID  int64  `json:"user_id"`
	}
	if err := json.Unmarshal(packet, &msg); err != nil {
		log.Printf("UDP invalid packet from %s: %v", addr.String(), err)
		return
	}

	key := ""
	switch msg.Type {
	case "subscribe":
		key = keyFor(msg.UserID, msg.MangaID)
		n.mu.Lock()
		n.subscribers[key] = addr
		n.mu.Unlock()
		log.Printf("UDP subscribed: %s at %s", key, addr.String())
	case "unsubscribe":
		key = keyFor(msg.UserID, msg.MangaID)
		n.mu.Lock()
		delete(n.subscribers, key)
		n.mu.Unlock()
		log.Printf("UDP unsubscribed: %s", key)
	default:
		log.Printf("UDP unknown type: %s", msg.Type)
	}
}

func keyFor(userID int64, mangaID string) string {
	if mangaID == "" {
		return "all"
	}
	return mangaID
}

// BroadcastNewChapter sends notifications to all subscribers watching mangaID
// or subscribers registered to receive all notifications ("all").
func (n *Notifier) BroadcastNewChapter(mangaID string, chapter int32, conn *net.UDPConn) {
	event := NewChapterEvent{
		Type:    "new_chapter",
		MangaID: mangaID,
		Chapter: chapter,
	}
	payload, _ := json.Marshal(event)

	n.mu.RLock()
	targets := make(map[*net.UDPAddr]bool)
	if addr, ok := n.subscribers[mangaID]; ok {
		targets[addr] = true
	}
	if addr, ok := n.subscribers["all"]; ok {
		targets[addr] = true
	}
	n.mu.RUnlock()

	for addr := range targets {
		if _, err := conn.WriteToUDP(payload, addr); err != nil {
			log.Printf("UDP send error to %s: %v", addr.String(), err)
		}
	}
}