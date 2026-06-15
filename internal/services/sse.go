package services

import (
	"encoding/json"
	"fmt"
	"sync"
)

type SSEEvent struct {
	Event string      `json:"event"`
	Data  interface{} `json:"data"`
}

func buildSSEEvent(event string, data interface{}) SSEEvent {
	return SSEEvent{Event: event, Data: data}
}

type SSEClient struct {
	UserID int64
	Send   chan string
	Done   chan struct{}
}

type SSEBus struct {
	mu       sync.RWMutex
	clients  map[int64]map[*SSEClient]bool
}

func NewSSEBus() *SSEBus {
	return &SSEBus{
		clients: make(map[int64]map[*SSEClient]bool),
	}
}

func (b *SSEBus) Subscribe(userID int64) *SSEClient {
	client := &SSEClient{
		UserID: userID,
		Send:   make(chan string, 16),
		Done:   make(chan struct{}),
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.clients[userID]; !ok {
		b.clients[userID] = make(map[*SSEClient]bool)
	}
	b.clients[userID][client] = true
	return client
}

func (b *SSEBus) Unsubscribe(userID int64, client *SSEClient) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if set, ok := b.clients[userID]; ok {
		if _, exists := set[client]; exists {
			delete(set, client)
			close(client.Send)
			close(client.Done)
			if len(set) == 0 {
				delete(b.clients, userID)
			}
		}
	}
}

func (b *SSEBus) SendToUser(userID int64, ev SSEEvent) {
	msg := formatSSE(ev)
	b.mu.RLock()
	defer b.mu.RUnlock()
	set, ok := b.clients[userID]
	if !ok {
		return
	}
	for c := range set {
		select {
		case c.Send <- msg:
		default:
		}
	}
}

func (b *SSEBus) Broadcast(ev SSEEvent) {
	msg := formatSSE(ev)
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, set := range b.clients {
		for c := range set {
			select {
			case c.Send <- msg:
			default:
			}
		}
	}
}

func formatSSE(ev SSEEvent) string {
	data, _ := json.Marshal(ev.Data)
	return fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Event, string(data))
}
