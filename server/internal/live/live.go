// Package live pushes spot updates to every open map. It takes each updated spot and
// gives back a {"type":"spot"} JSON message to every /v1/live WebSocket subscriber.
package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
)

const (
	queueSize    = 16
	pingEvery    = 30 * time.Second
	writeTimeout = 10 * time.Second
)

// Hub holds one queue of messages per subscriber.
// shortcut: the hub lives in one process, upgrade to Postgres LISTEN/NOTIFY when the server runs more than one instance.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

// NewHub returns a hub with no subscribers.
func NewHub() *Hub {
	return &Hub{subs: map[chan []byte]struct{}{}}
}

// Register adds the /v1/live route to mux.
func (h *Hub) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/live", h.serve)
}

// Broadcast queues spot for every subscriber without waiting on any of them.
// A subscriber whose queue is full is dropped, and its connection closed as too slow.
func (h *Hub) Broadcast(spot spots.Spot) error {
	msg, err := json.Marshal(struct {
		Type string     `json:"type"`
		Spot spots.Spot `json:"spot"`
	}{"spot", spot})
	if err != nil {
		return fmt.Errorf("marshal spot: %w", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- msg:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
	return nil
}

func (h *Hub) subscribe() chan []byte {
	ch := make(chan []byte, queueSize)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[ch] = struct{}{}
	return ch
}

// unsubscribe forgets ch. Broadcast may have dropped it already, so it isn't closed here.
func (h *Hub) unsubscribe(ch chan []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, ch)
}

// serve upgrades the request to a WebSocket and writes the subscriber's queue to it,
// with a ping every 30 seconds.
func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has already written the error response
	}
	defer func() { _ = c.CloseNow() }() // the connection is done either way
	ch := h.subscribe()
	defer h.unsubscribe(ch)
	// The client sends nothing, but reading is what notices that it closed.
	ctx := c.CloseRead(r.Context())
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				_ = c.Close(websocket.StatusPolicyViolation, "too slow") // dropped either way
				return
			}
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
