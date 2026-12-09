//go:build integration

package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"
	"github.com/Dhruvdubey17/SignalMap/server/internal/live"
	"github.com/Dhruvdubey17/SignalMap/server/internal/speedtest"
	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
	"github.com/Dhruvdubey17/SignalMap/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Points on and off the fixture campus in internal/campus/testdata.
const (
	northHallLon, northHallLat = -71.0885, 42.3385 // inside North Hall (way 101, 3 levels)
	offCampusLon, offCampusLat = -71.1000, 42.3500
)

// fixtureServer serves every route over a test database holding the fixture campus
// and no readings. It returns the server's URL and the pool.
func fixtureServer(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("SIGNALMAP_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("SIGNALMAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `TRUNCATE readings, buildings, campus`); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../campus/testdata/campus.geojson")
	if err != nil {
		t.Fatal(err)
	}
	outline, err := campus.ParseOutline(data)
	if err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile("../campus/testdata/map.json")
	if err != nil {
		t.Fatal(err)
	}
	buildings, err := campus.ParseBuildings(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadCampus(ctx, pool, outline, buildings, time.Now()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(Routes(pool, speedtest.NewStore(time.Now, 100_000, 50_000), live.NewHub(), nil, ""))
	t.Cleanup(srv.Close)
	return srv.URL, pool
}

// subscribe opens /v1/live and returns its messages. It returns once the hub holds
// the connection: the server answers pings only after it has subscribed.
func subscribe(t *testing.T, ctx context.Context, base string) <-chan string {
	t.Helper()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/v1/live", nil) //nolint:bodyclose // the websocket package closes it
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	messages := make(chan string, 16)
	go func() {
		defer close(messages)
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			messages <- string(data)
		}
	}()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	return messages
}

// phoneTest runs a whole speed test as a phone would and returns its token.
func phoneTest(t *testing.T, base, device string) string {
	t.Helper()
	status, body := call(t, "POST", base+"/v1/tests", `{"device_id":"`+device+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("POST /v1/tests = %d %s, want 201", status, body)
	}
	var created struct {
		Token       string `json:"token"`
		UploadBytes int    `json:"upload_bytes"`
		Pings       int    `json:"pings"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	test := base + "/v1/tests/" + created.Token
	for range created.Pings {
		if status, body := call(t, "GET", test+"/ping", ""); status != http.StatusNoContent {
			t.Fatalf("ping = %d %s, want 204", status, body)
		}
	}
	status, downloaded := call(t, "GET", test+"/download", "")
	if status != http.StatusOK {
		t.Fatalf("download = %d, want 200", status)
	}
	sum := sha256.Sum256([]byte(downloaded))
	if status, body := call(t, "POST", test+"/proof", `{"sha256":"`+hex.EncodeToString(sum[:])+`"}`); status != http.StatusOK {
		t.Fatalf("proof = %d %s, want 200", status, body)
	}
	if status, body := call(t, "POST", test+"/upload", strings.Repeat("\x00", created.UploadBytes)); status != http.StatusOK {
		t.Fatalf("upload = %d %s, want 200", status, body)
	}
	return created.Token
}

// readingBody is a phone's reading at a point, measured now, on floor 2.
func readingBody(token, device string, lon, lat float64) string {
	return fmt.Sprintf(`{"token":%q,"device_id":%q,"measured_at":%q,"lat":%v,"lon":%v,"accuracy_m":10,
		"floor":2,"signal":60,"platform":"android","network":"wifi"}`,
		token, device, time.Now().UTC().Format(time.RFC3339Nano), lat, lon)
}

// accepted is the 201 body of POST /v1/readings.
type accepted struct {
	ReadingID    int64       `json:"reading_id"`
	DownloadMbps float64     `json:"download_mbps"`
	UploadMbps   float64     `json:"upload_mbps"`
	LatencyMs    float64     `json:"latency_ms"`
	Outlier      bool        `json:"outlier"`
	Spot         *spots.Spot `json:"spot"`
}

// nextSpot waits for the next live message and returns its spot.
func nextSpot(t *testing.T, messages <-chan string) spots.Spot {
	t.Helper()
	select {
	case msg := <-messages:
		var got struct {
			Type string     `json:"type"`
			Spot spots.Spot `json:"spot"`
		}
		if err := json.Unmarshal([]byte(msg), &got); err != nil || got.Type != "spot" {
			t.Fatalf("live message %s is not a spot (%v)", msg, err)
		}
		return got.Spot
	case <-time.After(5 * time.Second):
		t.Fatal("no live message arrived")
		return spots.Spot{}
	}
}

func TestAPhoneTestShowsUpOnTheLiveMap(t *testing.T) {
	base, _ := fixtureServer(t)
	if status, body := call(t, "GET", base+"/healthz", ""); status != http.StatusOK {
		t.Fatalf("GET /healthz = %d %s, want 200", status, body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	messages := subscribe(t, ctx, base)
	device := "0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"

	token := phoneTest(t, base, device)
	status, body := call(t, "POST", base+"/v1/readings", readingBody(token, device, northHallLon, northHallLat))
	if status != http.StatusCreated {
		t.Fatalf("POST /v1/readings = %d %s, want 201", status, body)
	}
	var got accepted
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.ReadingID == 0 || got.DownloadMbps <= 0 || got.UploadMbps <= 0 || got.LatencyMs <= 0 || got.Outlier {
		t.Errorf("POST /v1/readings = %s, want an id, three server-timed numbers and no flag", body)
	}
	if got.Spot == nil || got.Spot.BuildingID == nil || *got.Spot.BuildingID != 101 || got.Spot.DownloadMbps != got.DownloadMbps {
		t.Fatalf("spot = %+v, want North Hall's spot at this reading's speed", got.Spot)
	}

	if live := nextSpot(t, messages); !reflect.DeepEqual(live, *got.Spot) {
		t.Errorf("live spot = %+v, want %+v", live, *got.Spot)
	}

	status, body = call(t, "GET", base+"/v1/spots?min_devices=1", "")
	var list []spots.Spot
	if err := json.Unmarshal([]byte(body), &list); err != nil || status != http.StatusOK {
		t.Fatalf("GET /v1/spots = %d %s (%v), want 200 and a list", status, body, err)
	}
	if len(list) != 1 || !reflect.DeepEqual(list[0], *got.Spot) {
		t.Errorf("GET /v1/spots = %s, want just %+v", body, *got.Spot)
	}
}

func TestARejectedReadingBroadcastsNothing(t *testing.T) {
	base, _ := fixtureServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	messages := subscribe(t, ctx, base)

	device := "0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"
	token := phoneTest(t, base, device)
	status, body := call(t, "POST", base+"/v1/readings", readingBody(token, device, offCampusLon, offCampusLat))
	if status != http.StatusUnprocessableEntity || body != `{"error":"rejected","reasons":["off_campus"]}`+"\n" {
		t.Errorf("off campus: POST /v1/readings = %d %s, want 422 off_campus", status, body)
	}
	status, body = call(t, "POST", base+"/v1/readings", readingBody("feed", device, northHallLon, northHallLat))
	if status != http.StatusUnprocessableEntity || body != `{"error":"rejected","reasons":["unknown_token"]}`+"\n" {
		t.Errorf("unknown token: POST /v1/readings = %d %s, want 422 unknown_token", status, body)
	}

	// An accepted reading afterwards must be the first message to arrive.
	other := "6f1e0c4b-9a8b-4c3e-8d2f-0b7e4c2a5f1d"
	token = phoneTest(t, base, other)
	status, body = call(t, "POST", base+"/v1/readings", readingBody(token, other, northHallLon, northHallLat))
	if status != http.StatusCreated {
		t.Fatalf("POST /v1/readings = %d %s, want 201", status, body)
	}
	var got accepted
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if live := nextSpot(t, messages); got.Spot == nil || !reflect.DeepEqual(live, *got.Spot) {
		t.Errorf("first live spot = %+v, want the accepted reading's %+v", live, got.Spot)
	}
}

func TestAReadingOverTheHourlyLimitGetsRetryAfterInWholeSeconds(t *testing.T) {
	base, pool := fixtureServer(t)
	device := "0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"
	token := phoneTest(t, base, device)
	// 20 readings received half an hour ago, so the oldest leaves the hour in just under 1800 s.
	_, err := pool.Exec(context.Background(), `
		INSERT INTO readings (device_id, measured_at, received_at, cell_x, cell_y, accuracy_m,
		                      download_mbps, upload_mbps, latency_ms, platform)
		SELECT $1, $2, $2, 0, 0, 10, 100, 50, 15, 'android' FROM generate_series(1, 20)`,
		device, time.Now().Add(-30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	status, body := call(t, "POST", base+"/v1/readings", readingBody(token, device, northHallLon, northHallLat))
	if status != http.StatusTooManyRequests || body != `{"error":"rate_limited","retry_after_s":1800}`+"\n" {
		t.Errorf("POST /v1/readings = %d %s, want 429 with retry_after_s 1800", status, body)
	}
}

func TestBuildingsComeBackWithTheirOutlines(t *testing.T) {
	base, pool := fixtureServer(t)
	var want int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM buildings`).Scan(&want); err != nil {
		t.Fatal(err)
	}
	status, body := call(t, "GET", base+"/v1/buildings", "")
	var list []struct {
		ID      int64   `json:"id"`
		Name    *string `json:"name"`
		Levels  *int    `json:"levels"`
		Outline struct {
			Type        string          `json:"type"`
			Coordinates [][][][]float64 `json:"coordinates"`
		} `json:"outline"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || status != http.StatusOK {
		t.Fatalf("GET /v1/buildings = %d %s (%v), want 200 and a list", status, body, err)
	}
	if len(list) != want || want == 0 {
		t.Fatalf("got %d buildings, want the %d loaded", len(list), want)
	}
	for _, b := range list {
		if b.Outline.Type != "MultiPolygon" || len(b.Outline.Coordinates) == 0 {
			t.Errorf("building %d outline = %+v, want a MultiPolygon", b.ID, b.Outline)
		}
		if b.ID == 101 && (b.Name == nil || *b.Name != "North Hall" || b.Levels == nil || *b.Levels != 3) {
			t.Errorf("building 101 = %v %v, want North Hall with 3 levels", b.Name, b.Levels)
		}
		if b.ID == 102 && (b.Name != nil || b.Levels != nil) {
			t.Errorf("building 102 = %v %v, want no name and no levels", b.Name, b.Levels)
		}
	}
}
