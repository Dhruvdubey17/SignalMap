package live

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
)

var snell = spots.Spot{
	BuildingID:   new(int64(24112361)),
	Building:     new("Snell Library"),
	Floor:        new(2),
	Cell:         [2]int{13042, 188650},
	Lat:          42.33842,
	Lon:          -71.08803,
	DownloadMbps: 312.4,
	UploadMbps:   188,
	LatencyMs:    9.1,
	Signal:       new(71.0),
	Readings:     14,
	Devices:      6,
	LastSeen:     time.Date(2026, 12, 8, 14, 2, 11, 0, time.UTC),
}

// startHub serves a new hub's /v1/live and returns the hub and the WebSocket URL.
func startHub(t *testing.T) (*Hub, string) {
	t.Helper()
	h := NewHub()
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return h, "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/live"
}

func dial(t *testing.T, ctx context.Context, url string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(ctx, url, nil) //nolint:bodyclose // the websocket package closes it
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// waitForSubscribers waits until the hub holds n subscribers, since the server
// subscribes a connection a moment after the client's dial returns.
func waitForSubscribers(t *testing.T, h *Hub, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		h.mu.Lock()
		got := len(h.subs)
		h.mu.Unlock()
		if got == n {
			return
		}
	}
	t.Fatalf("the hub never reached %d subscribers", n)
}

func readMessage(t *testing.T, ctx context.Context, c *websocket.Conn) string {
	t.Helper()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(data)
}

func spotMessage(t *testing.T, s spots.Spot) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return `{"type":"spot","spot":` + string(data) + `}`
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestASubscriberReceivesABroadcastSpot(t *testing.T) {
	ctx := testContext(t)
	h, url := startHub(t)
	c := dial(t, ctx, url)
	waitForSubscribers(t, h, 1)

	if err := h.Broadcast(snell); err != nil {
		t.Fatal(err)
	}

	if got, want := readMessage(t, ctx, c), spotMessage(t, snell); got != want {
		t.Errorf("message:\n got %s\nwant %s", got, want)
	}
}

func TestEverySubscriberReceivesTheSameSpot(t *testing.T) {
	ctx := testContext(t)
	h, url := startHub(t)
	conns := []*websocket.Conn{dial(t, ctx, url), dial(t, ctx, url), dial(t, ctx, url)}
	waitForSubscribers(t, h, len(conns))

	if err := h.Broadcast(snell); err != nil {
		t.Fatal(err)
	}

	want := spotMessage(t, snell)
	for i, c := range conns {
		if got := readMessage(t, ctx, c); got != want {
			t.Errorf("subscriber %d:\n got %s\nwant %s", i, got, want)
		}
	}
}

func TestASlowSubscriberIsDroppedWithoutBlockingOthers(t *testing.T) {
	ctx := testContext(t)
	h, url := startHub(t)
	slow := h.subscribe() // never read, like a phone on a stalled network
	fast := dial(t, ctx, url)
	waitForSubscribers(t, h, 2)

	want := spotMessage(t, snell)
	for i := range queueSize + 1 {
		if err := h.Broadcast(snell); err != nil {
			t.Fatal(err)
		}
		if got := readMessage(t, ctx, fast); got != want {
			t.Fatalf("message %d to the fast subscriber:\n got %s\nwant %s", i, got, want)
		}
	}

	queued := 0
	for range slow {
		queued++
	}
	if queued != queueSize {
		t.Errorf("the slow subscriber's queue held %d messages when it was closed, want %d", queued, queueSize)
	}
	waitForSubscribers(t, h, 1)
}

func TestAClosedConnectionIsRemovedFromTheHub(t *testing.T) {
	ctx := testContext(t)
	h, url := startHub(t)
	c := dial(t, ctx, url)
	waitForSubscribers(t, h, 1)

	if err := c.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}

	waitForSubscribers(t, h, 0)
}
