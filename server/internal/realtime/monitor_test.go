package realtime

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRunStatusMonitorSkipsWithoutSubscribers(t *testing.T) {
	hub := NewHub()
	var calls atomic.Int32
	refresh := func(context.Context) error {
		calls.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunStatusMonitor(ctx, hub, 20*time.Millisecond, refresh, discardLogger())
		close(done)
	}()

	time.Sleep(140 * time.Millisecond)
	cancel()
	<-done

	if calls.Load() != 0 {
		t.Fatalf("refresh called %d times without subscribers", calls.Load())
	}
}

func TestRunStatusMonitorRefreshesWithSubscribers(t *testing.T) {
	hub := NewHub()
	_, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	var calls atomic.Int32
	refresh := func(context.Context) error {
		calls.Add(1)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunStatusMonitor(ctx, hub, 20*time.Millisecond, refresh, discardLogger())
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	if calls.Load() < 2 {
		t.Fatalf("refresh called %d times, want at least 2", calls.Load())
	}
}

func TestRunStatusMonitorDisabledInterval(t *testing.T) {
	done := make(chan struct{})
	go func() {
		RunStatusMonitor(context.Background(), NewHub(), 0, func(context.Context) error { return nil }, discardLogger())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("monitor with interval 0 must return immediately")
	}
}

func TestRunStatusMonitorKeepsGoingAfterRefreshError(t *testing.T) {
	hub := NewHub()
	_, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	var calls atomic.Int32
	refresh := func(context.Context) error {
		calls.Add(1)
		return io.ErrUnexpectedEOF
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunStatusMonitor(ctx, hub, 15*time.Millisecond, refresh, discardLogger())
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	if calls.Load() < 2 {
		t.Fatalf("monitor stopped after refresh error, calls = %d", calls.Load())
	}
}
