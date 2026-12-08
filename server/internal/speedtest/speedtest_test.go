package speedtest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const device = "0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"

// fakeClock only moves when a test moves it, plus tick on every reading.
type fakeClock struct {
	mu   sync.Mutex
	t    time.Time
	tick time.Duration
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.t
	c.t = c.t.Add(c.tick)
	return t
}

// start serves a fresh store on localhost.
func start(t *testing.T, downloadBytes, uploadBytes int64) (*Store, *fakeClock, string) {
	t.Helper()
	clock := &fakeClock{t: time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)}
	store := NewStore(clock.now, downloadBytes, uploadBytes)
	mux := http.NewServeMux()
	store.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return store, clock, srv.URL
}

// call sends a request and returns the status, the headers and the whole body.
func call(t *testing.T, method, url, body string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, got
}

func TestDownloadSendsExactlyTheAdvertisedBytes(t *testing.T) {
	_, _, base := start(t, 100_000, 1000)
	status, _, body := call(t, "POST", base+"/v1/tests", `{"device_id":"`+device+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("POST /v1/tests = %d %s, want 201", status, body)
	}
	var created struct {
		Token         string `json:"token"`
		DownloadBytes int64  `json:"download_bytes"`
		UploadBytes   int64  `json:"upload_bytes"`
		Pings         int    `json:"pings"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if len(created.Token) != 32 || created.DownloadBytes != 100_000 || created.UploadBytes != 1000 || created.Pings != 5 {
		t.Fatalf("created = %+v, want a 32 character token, 100000, 1000 and 5 pings", created)
	}

	status, header, got := call(t, "GET", base+"/v1/tests/"+created.Token+"/download", "")
	if status != http.StatusOK || len(got) != 100_000 || header.Get("Content-Length") != "100000" {
		t.Errorf("download = %d, %d bytes, Content-Length %q, want 200 and 100000", status, len(got), header.Get("Content-Length"))
	}
	if ct, cc := header.Get("Content-Type"), header.Get("Cache-Control"); ct != "application/octet-stream" || cc != "no-store" {
		t.Errorf("headers = %q, %q, want application/octet-stream and no-store", ct, cc)
	}
	if bytes.Count(got, []byte{0}) > 1000 {
		t.Error("download looks like zeros, want pseudo-random bytes")
	}
}
