package realtime

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// receiveEvent waits for one event.
func receiveEvent(t *testing.T, events <-chan Event) Event {
	t.Helper()
	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("event channel closed unexpectedly")
		}
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for event")
		return Event{}
	}
}

func TestHubSubscribePublishUnsubscribe(t *testing.T) {
	hub := NewHub()
	if hub.HasSubscribers() || hub.SubscriberCount() != 0 {
		t.Fatal("new hub should have no subscribers")
	}

	first, unsubscribeFirst := hub.Subscribe()
	second, unsubscribeSecond := hub.Subscribe()
	if !hub.HasSubscribers() || hub.SubscriberCount() != 2 {
		t.Fatalf("subscriber count = %d", hub.SubscriberCount())
	}

	hub.Publish("node", map[string]string{"name": "gh-runner-01"})
	for _, events := range []<-chan Event{first, second} {
		event := receiveEvent(t, events)
		if event.Name != "node" {
			t.Fatalf("event name = %q", event.Name)
		}
		var payload map[string]string
		if err := json.Unmarshal(event.Data, &payload); err != nil {
			t.Fatalf("decode event data: %v", err)
		}
		if payload["name"] != "gh-runner-01" {
			t.Fatalf("payload = %+v", payload)
		}
	}

	unsubscribeFirst()
	unsubscribeFirst() // idempotent
	if hub.SubscriberCount() != 1 {
		t.Fatalf("subscriber count = %d, want 1", hub.SubscriberCount())
	}
	unsubscribeSecond()
	if hub.HasSubscribers() || hub.SubscriberCount() != 0 {
		t.Fatalf("subscriber count = %d, want 0", hub.SubscriberCount())
	}
}

func TestHubSlowSubscriberDoesNotBlock(t *testing.T) {
	hub := NewHub()
	_, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			hub.Publish("summary", map[string]int{"value": i})
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a slow subscriber")
	}
}

func TestHubIgnoresUnmarshalablePayload(t *testing.T) {
	hub := NewHub()
	events, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	hub.Publish("bad", make(chan int))
	select {
	case event := <-events:
		t.Fatalf("unexpected event: %+v", event)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestHubConcurrentPublish(t *testing.T) {
	hub := NewHub()
	events, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			hub.Publish("node", map[string]int{"index": i})
		}(i)
	}
	wg.Wait()

	// At least one event must arrive and no publish may panic on closed channels.
	event := receiveEvent(t, events)
	if event.Name != "node" || !strings.Contains(string(event.Data), "index") {
		t.Fatalf("unexpected event: %+v", event)
	}
}
