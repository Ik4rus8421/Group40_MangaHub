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
	subscribers map[string]map[string]*net.UDPAddr // key -> addrString -> addr
}

func NewNotifier() *Notifier {
	return &Notifier{
		subscribers: make(map[string]map[string]*net.UDPAddr),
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

	switch msg.Type {
	case "subscribe":
		key := keyFor(msg.UserID, msg.MangaID)
		n.mu.Lock()
		if n.subscribers[key] == nil {
			n.subscribers[key] = make(map[string]*net.UDPAddr)
		}
		n.subscribers[key][addr.String()] = addr
		n.mu.Unlock()
		log.Printf("UDP subscribed: %s at %s", key, addr.String())

	case "unsubscribe":
		key := keyFor(msg.UserID, msg.MangaID)
		n.mu.Lock()
		if m := n.subscribers[key]; m != nil {
			delete(m, addr.String())
			if len(m) == 0 {
				delete(n.subscribers, key)
			}
		}
		n.mu.Unlock()
		log.Printf("UDP unsubscribed: %s at %s", key, addr.String())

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

func (n *Notifier) BroadcastNewChapter(mangaID string, chapter int32, conn *net.UDPConn) {
	event := NewChapterEvent{
		Type:    "new_chapter",
		MangaID: mangaID,
		Chapter: chapter,
	}
	payload, _ := json.Marshal(event)

	n.mu.RLock()
	targets := make(map[string]*net.UDPAddr)
	if m := n.subscribers[mangaID]; m != nil {
		for k, v := range m {
			targets[k] = v
		}
	}
	if m := n.subscribers["all"]; m != nil {
		for k, v := range m {
			targets[k] = v
		}
	}
	n.mu.RUnlock()

	for _, addr := range targets {
		if _, err := conn.WriteToUDP(payload, addr); err != nil {
			log.Printf("UDP send error to %s: %v", addr.String(), err)
		}
	}
}