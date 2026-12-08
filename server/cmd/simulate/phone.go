package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/reading"
	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
	"github.com/coder/websocket"
)

// sim plays the phones against the server and keeps what came back.
type sim struct {
	client        *http.Client
	phones        chan struct{} // one slot per phone testing at once
	busy          atomic.Int64  // 503 busy answers, each retried
	downloadBytes atomic.Int64
	uploadBytes   atomic.Int64

	mu       sync.Mutex
	outcomes []outcome
}

// outcome is how the server answered one reading, or why the test broke before it.
type outcome struct {
	test    *test
	class   string // the test's class, or "replay" for its second send
	err     string // set when the run broke, which is not a verdict of the server
	status  int
	reasons []string
	id      int64
	outlier bool
	got     speeds          // the server's own numbers, when accepted
	spot    json.RawMessage // the updated spot exactly as sent, null when it has no kept readings
	sentAt  time.Time
	took    time.Duration
}

func newSim() *sim {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = phonesAtOnce * 2 // keep connections instead of opening thousands
	return &sim{
		client: &http.Client{Transport: transport, Timeout: 2 * time.Minute},
		phones: make(chan struct{}, phonesAtOnce),
	}
}

// play runs every phone at once, with at most phonesAtOnce testing at any moment.
func (s *sim) play(p plan) {
	var wg sync.WaitGroup
	for _, tests := range p.phones {
		wg.Go(func() { s.runPhone(tests) })
	}
	for _, pair := range p.teleports {
		wg.Go(func() { s.runTeleport(pair) })
	}
	wg.Wait()
}

func (s *sim) runPhone(tests []*test) {
	for _, t := range tests {
		time.Sleep(t.wait)
		s.phones <- struct{}{}
		token, err := s.speedTest(t)
		if err != nil {
			s.record(outcome{test: t, class: t.class, err: err.Error()})
		} else {
			req := t.reading(token)
			s.post(t, t.class, req)
			if t.replay {
				s.post(t, "replay", req)
			}
		}
		<-s.phones
	}
}

// runTeleport runs both speed tests first, so the two readings go out exactly 5 seconds apart.
func (s *sim) runTeleport(pair [2]*test) {
	var tokens [2]string
	for i, t := range pair {
		s.phones <- struct{}{}
		token, err := s.speedTest(t)
		<-s.phones
		if err != nil {
			s.record(outcome{test: t, class: t.class, err: err.Error()})
			return
		}
		tokens[i] = token
	}
	s.post(pair[0], pair[0].class, pair[0].reading(tokens[0]))
	time.Sleep(5 * time.Second)
	s.post(pair[1], pair[1].class, pair[1].reading(tokens[1]))
}

// speedTest runs the phone side of a speed test at the test's speeds and returns its
// token. An empty token means the server refused this device a new session (429).
func (s *sim) speedTest(t *test) (string, error) {
	body, err := json.Marshal(map[string]string{"device_id": t.device.String()})
	if err != nil {
		return "", fmt.Errorf("encode device: %w", err)
	}
	status, data, err := s.call(http.MethodPost, "/v1/tests", body, 0)
	if err == nil && status == http.StatusTooManyRequests {
		return "", nil
	}
	if err := check("start", status, http.StatusCreated, err); err != nil {
		return "", err
	}
	var session struct {
		Token         string `json:"token"`
		DownloadBytes int64  `json:"download_bytes"`
		UploadBytes   int64  `json:"upload_bytes"`
	}
	if err := json.Unmarshal(data, &session); err != nil {
		return "", fmt.Errorf("read session: %w", err)
	}
	s.downloadBytes.Store(session.DownloadBytes)
	s.uploadBytes.Store(session.UploadBytes)
	path := "/v1/tests/" + session.Token

	for i := range 5 {
		if i > 0 {
			time.Sleep(time.Duration(t.speeds[latency] * float64(time.Millisecond)))
		}
		status, _, err := s.call(http.MethodGet, path+"/ping", nil, 0)
		if err := check("ping", status, http.StatusNoContent, err); err != nil {
			return "", err
		}
	}

	sum, err := s.download(path+"/download", t.speeds[download])
	if err != nil {
		return "", err
	}
	proof, want := hex.EncodeToString(sum), http.StatusOK
	if t.wrongHash != "" {
		proof, want = t.wrongHash, http.StatusUnprocessableEntity
	}
	body, err = json.Marshal(map[string]string{"sha256": proof})
	if err != nil {
		return "", fmt.Errorf("encode proof: %w", err)
	}
	status, _, err = s.call(http.MethodPost, path+"/proof", body, 0)
	if err := check("proof", status, want, err); err != nil {
		return "", err
	}

	status, _, err = s.call(http.MethodPost, path+"/upload", make([]byte, session.UploadBytes), t.speeds[upload])
	if err := check("upload", status, http.StatusOK, err); err != nil {
		return "", err
	}
	return session.Token, nil
}

// reading is the body the phone sends after its test, measured now.
func (t *test) reading(token string) reading.Request {
	return reading.Request{
		Token:      token,
		DeviceID:   t.device.String(),
		MeasuredAt: time.Now().UTC(),
		Lat:        t.lat,
		Lon:        t.lon,
		AccuracyM:  10,
		Floor:      t.floor,
		Platform:   "android",
		Network:    "wifi",
	}
}

// post sends one reading and records the answer and how long it took.
func (s *sim) post(t *test, class string, req reading.Request) {
	o := outcome{test: t, class: class}
	body, err := json.Marshal(req)
	if err != nil {
		o.err = fmt.Sprintf("encode reading: %v", err)
		s.record(o)
		return
	}
	o.sentAt = time.Now()
	status, data, err := s.call(http.MethodPost, "/v1/readings", body, 0)
	o.took = time.Since(o.sentAt)
	o.status = status
	var answer struct {
		Error        string          `json:"error"`
		Reasons      []string        `json:"reasons"`
		ReadingID    int64           `json:"reading_id"`
		DownloadMbps float64         `json:"download_mbps"`
		UploadMbps   float64         `json:"upload_mbps"`
		LatencyMs    float64         `json:"latency_ms"`
		Outlier      bool            `json:"outlier"`
		Spot         json.RawMessage `json:"spot"`
	}
	if err == nil {
		err = json.Unmarshal(data, &answer)
	}
	switch {
	case err != nil:
		o.err = fmt.Sprintf("reading: %v", err)
	case status == http.StatusCreated:
		o.id, o.outlier, o.spot = answer.ReadingID, answer.Outlier, answer.Spot
		o.got = speeds{answer.DownloadMbps, answer.UploadMbps, answer.LatencyMs}
	case status == http.StatusUnprocessableEntity:
		o.reasons = answer.Reasons
	case status == http.StatusTooManyRequests:
		o.reasons = []string{answer.Error}
	default:
		o.err = fmt.Sprintf("reading answered %d", status)
	}
	s.record(o)
}

func (s *sim) record(o outcome) {
	s.mu.Lock()
	s.outcomes = append(s.outcomes, o)
	s.mu.Unlock()
}

// call sends one request and reads the whole answer. A 503 busy is retried, since the
// server shares 20 transfer slots and more phones than that run at once. A body sent
// at mbps above 0 goes through a throttle.
func (s *sim) call(method, path string, body []byte, mbps float64) (int, []byte, error) {
	for {
		var r io.Reader = bytes.NewReader(body)
		if mbps > 0 {
			r = &throttledReader{r: r, mbps: mbps}
		}
		req, err := http.NewRequest(method, serverURL+path, r)
		if err != nil {
			return 0, nil, fmt.Errorf("build %s %s: %w", method, path, err)
		}
		req.ContentLength = int64(len(body))
		resp, err := s.client.Do(req)
		if err != nil {
			return 0, nil, fmt.Errorf("%s %s: %w", method, path, err)
		}
		data, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close() // read in full above
		if err != nil {
			return 0, nil, fmt.Errorf("read %s %s: %w", method, path, err)
		}
		if resp.StatusCode != http.StatusServiceUnavailable {
			return resp.StatusCode, data, nil
		}
		s.busy.Add(1)
		time.Sleep(20 * time.Millisecond)
	}
}

// download reads the test's bytes through a throttle at mbps and returns their SHA-256.
// A 503 busy is retried, as in call.
func (s *sim) download(path string, mbps float64) ([]byte, error) {
	for {
		resp, err := s.client.Get(serverURL + path)
		if err != nil {
			return nil, fmt.Errorf("download: %w", err)
		}
		hash := sha256.New()
		_, err = io.Copy(hash, &throttledReader{r: resp.Body, mbps: mbps})
		_ = resp.Body.Close() // read in full above
		if err != nil {
			return nil, fmt.Errorf("download: %w", err)
		}
		switch resp.StatusCode {
		case http.StatusOK:
			return hash.Sum(nil), nil
		case http.StatusServiceUnavailable:
			s.busy.Add(1)
			time.Sleep(20 * time.Millisecond)
		default:
			return nil, fmt.Errorf("download answered %d", resp.StatusCode)
		}
	}
}

// check names the speed test step that failed or answered other than want.
func check(step string, status, want int, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", step, err)
	}
	if status != want {
		return fmt.Errorf("%s answered %d, want %d", step, status, want)
	}
	return nil
}

func (s *sim) getSpots() ([]spots.Spot, error) {
	status, data, err := s.call(http.MethodGet, "/v1/spots?min_devices=3&limit=200", nil, 0)
	if err := check("spots", status, http.StatusOK, err); err != nil {
		return nil, err
	}
	var list []spots.Spot
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("read spots: %w", err)
	}
	return list, nil
}

// listener is when each live spot message reached one subscriber, keyed by the spot's
// JSON exactly as the server sent it, which is also how the reading's 201 carries it.
type listener struct {
	arrivals map[string][]time.Time
	dropped  string // why the connection ended before the run did, if it did
}

// listen subscribes to /v1/live and returns once the hub holds the connection. When ctx
// ends, the listener is sent on heard.
func listen(ctx context.Context, heard chan<- listener) error {
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(serverURL, "http")+"/v1/live", nil) //nolint:bodyclose // the websocket package closes it
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	go func() {
		defer c.CloseNow() //nolint:errcheck // the run is over, so a close error loses nothing
		l := listener{arrivals: map[string][]time.Time{}}
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				if ctx.Err() == nil {
					l.dropped = err.Error()
				}
				heard <- l
				return
			}
			at := time.Now()
			var msg struct {
				Type string          `json:"type"`
				Spot json.RawMessage `json:"spot"`
			}
			if json.Unmarshal(data, &msg) == nil && msg.Type == "spot" {
				l.arrivals[string(msg.Spot)] = append(l.arrivals[string(msg.Spot)], at)
			}
		}
	}()
	// The server answers pings only once it has subscribed this connection.
	if err := c.Ping(ctx); err != nil {
		return fmt.Errorf("ping live: %w", err)
	}
	return nil
}
