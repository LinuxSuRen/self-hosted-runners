// Package realtime implements the in-process SSE fan-out used by the live
// status view and the background status monitor.
package realtime

import (
	"encoding/json"
	"sync"
)

// subscriberBuffer is the per-subscriber queue size. Slow clients drop events
// instead of blocking the publisher.
const subscriberBuffer = 32

// Event is one SSE event with its JSON-encoded payload.
type Event struct {
	Name string
	Data []byte
}

// Hub fans out events to every subscribed SSE client.
type Hub struct {
	mu          sync.RWMutex
	subscribers map[int64]chan Event
	nextID      int64
}

// NewHub creates an empty hub.
func NewHub() *Hub {
	return &Hub{subscribers: make(map[int64]chan Event)}
}

// Subscribe registers a client and returns its event channel plus an
// idempotent unsubscribe function.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	id := h.nextID
	h.nextID++
	events := make(chan Event, subscriberBuffer)
	h.subscribers[id] = events

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if channel, ok := h.subscribers[id]; ok {
				delete(h.subscribers, id)
				close(channel)
			}
		})
	}
	return events, unsubscribe
}

// Publish serializes payload and delivers the event to every subscriber.
// Slow subscribers lose events rather than blocking the caller.
func (h *Hub) Publish(name string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	event := Event{Name: name, Data: data}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, events := range h.subscribers {
		select {
		case events <- event:
		default:
			// Slow client: drop this event, the next snapshot will resync it.
		}
	}
}

// HasSubscribers reports whether at least one SSE client is connected.
func (h *Hub) HasSubscribers() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subscribers) > 0
}

// SubscriberCount returns the number of connected SSE clients.
func (h *Hub) SubscriberCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subscribers)
}
