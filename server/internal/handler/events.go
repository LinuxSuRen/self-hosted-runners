package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
)

const (
	// sseRetryMillis tells EventSource to reconnect after three seconds.
	sseRetryMillis = 3000
	// sseHeartbeatInterval keeps proxies from closing idle connections.
	sseHeartbeatInterval = 20 * time.Second
)

// events implements GET /api/v1/events (Server-Sent Events).
//
// Sequence per docs/api.md §9: retry hint, one snapshot event, then node /
// summary increments and a ": ping" heartbeat every 20 seconds.
func (h *Handler) events(c *gin.Context) {
	if h.hub == nil {
		h.writeError(c, apperr.Internal(fmt.Errorf("realtime hub is not configured")))
		return
	}
	// Build the snapshot before writing headers so failures still get JSON.
	snapshot, err := h.service.Snapshot()
	if err != nil {
		h.writeError(c, err)
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		h.writeError(c, apperr.Internal(fmt.Errorf("streaming is not supported by this connection")))
		return
	}

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	if _, err := fmt.Fprintf(c.Writer, "retry: %d\n\n", sseRetryMillis); err != nil {
		return
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		h.logger.Error("encode snapshot event failed", "error", err)
		return
	}
	if _, err := fmt.Fprintf(c.Writer, "event: snapshot\ndata: %s\n\n", data); err != nil {
		return
	}
	flusher.Flush()

	events, unsubscribe := h.hub.Subscribe()
	defer unsubscribe()

	heartbeat := time.NewTicker(sseHeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event.Name, event.Data); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := io.WriteString(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
