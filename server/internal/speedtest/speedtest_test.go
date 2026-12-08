package speedtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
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

// newTest creates a session for the device and returns its test URL.
func newTest(t *testing.T, base, device string) string {
	t.Helper()
	status, _, body := call(t, "POST", base+"/v1/tests", `{"device_id":"`+device+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("POST /v1/tests = %d %s, want 201", status, body)
	}
	var created struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	return base + "/v1/tests/" + created.Token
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

func TestTheRightHashGivesADownloadSpeed(t *testing.T) {
	_, clock, base := start(t, 1_000_000, 1000)
	test := newTest(t, base, device)
	_, _, got := call(t, "GET", test+"/download", "")
	clock.advance(2 * time.Second)
	sum := sha256.Sum256(got)

	status, _, body := call(t, "POST", test+"/proof", `{"sha256":"`+hex.EncodeToString(sum[:])+`"}`)
	if status != http.StatusOK {
		t.Fatalf("proof = %d %s, want 200", status, body)
	}
	var proof struct {
		DownloadMbps float64 `json:"download_mbps"`
	}
	if err := json.Unmarshal(body, &proof); err != nil {
		t.Fatal(err)
	}
	// 8 000 000 bits in 2 seconds.
	if proof.DownloadMbps != 4 {
		t.Errorf("download_mbps = %v, want 4", proof.DownloadMbps)
	}
}

func TestAWrongHashIsRefused(t *testing.T) {
	_, _, base := start(t, 100_000, 1000)
	wrong := strings.Repeat("ab", 32)
	tests := []struct {
		name     string
		download bool
		body     string
		want     int
	}{
		{"a hash of other bytes", true, `{"sha256":"` + wrong + `"}`, http.StatusUnprocessableEntity},
		{"not hex", true, `{"sha256":"not a hash"}`, http.StatusUnprocessableEntity},
		{"no download yet", false, `{"sha256":"` + wrong + `"}`, http.StatusUnprocessableEntity},
		{"malformed JSON", true, `{"sha256":`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		test := newTest(t, base, device)
		if tt.download {
			call(t, "GET", test+"/download", "")
		}
		if status, _, body := call(t, "POST", test+"/proof", tt.body); status != tt.want {
			t.Errorf("%s: proof = %d %s, want %d", tt.name, status, body, tt.want)
		}
	}
}

func TestTheDownloadCanRunOnlyOnce(t *testing.T) {
	_, _, base := start(t, 100_000, 1000)
	test := newTest(t, base, device)
	if status, _, _ := call(t, "GET", test+"/download", ""); status != http.StatusOK {
		t.Fatalf("first download = %d, want 200", status)
	}
	if status, _, _ := call(t, "GET", test+"/download", ""); status != http.StatusConflict {
		t.Errorf("second download = %d, want 409", status)
	}
}

func TestATokenExpiresAfterTenMinutes(t *testing.T) {
	_, clock, base := start(t, 100_000, 1000)
	early, late := newTest(t, base, device), newTest(t, base, device)

	clock.advance(10*time.Minute - time.Second)
	if status, _, _ := call(t, "GET", early+"/download", ""); status != http.StatusOK {
		t.Errorf("download at 9:59 = %d, want 200", status)
	}
	clock.advance(time.Second)
	if status, _, _ := call(t, "GET", late+"/download", ""); status != http.StatusGone {
		t.Errorf("download at 10:00 = %d, want 410", status)
	}
	if status, _, body := call(t, "POST", early+"/proof", `{"sha256":""}`); status != http.StatusGone {
		t.Errorf("proof at 10:00 = %d %s, want 410", status, body)
	}
	if status, _, body := call(t, "GET", base+"/v1/tests/feed/download", ""); status != http.StatusNotFound {
		t.Errorf("unknown token = %d %s, want 404", status, body)
	}
}

func TestLatencyIsTheSmallestGapBetweenPings(t *testing.T) {
	tests := []struct {
		name      string
		gaps      []time.Duration
		wantPings int
		wantMs    float64
	}{
		{"the smallest of three gaps", []time.Duration{20 * time.Millisecond, 8 * time.Millisecond, 15 * time.Millisecond}, 4, 8},
		{"a ping in the same instant is not recorded", []time.Duration{20 * time.Millisecond, 0, 15 * time.Millisecond}, 3, 15},
		{"one ping has no gap", nil, 1, 0},
	}
	for _, tt := range tests {
		store, clock, base := start(t, 100_000, 1000)
		test := newTest(t, base, device)
		call(t, "GET", test+"/ping", "")
		for _, gap := range tt.gaps {
			clock.advance(gap)
			if status, _, body := call(t, "GET", test+"/ping", ""); status != http.StatusNoContent {
				t.Fatalf("%s: ping = %d %s, want 204", tt.name, status, body)
			}
		}
		s := store.Claim(strings.TrimPrefix(test, base+"/v1/tests/"))
		if s.Pings != tt.wantPings || s.LatencyMs != tt.wantMs {
			t.Errorf("%s: pings %d, latency %v ms, want %d and %v", tt.name, s.Pings, s.LatencyMs, tt.wantPings, tt.wantMs)
		}
	}
}

func TestPingsAfterTheDownloadAreIgnored(t *testing.T) {
	store, clock, base := start(t, 100_000, 1000)
	test := newTest(t, base, device)
	for range 3 {
		clock.advance(10 * time.Millisecond)
		call(t, "GET", test+"/ping", "")
	}
	call(t, "GET", test+"/download", "")
	clock.advance(time.Millisecond)
	if status, _, body := call(t, "GET", test+"/ping", ""); status != http.StatusNoContent {
		t.Errorf("ping after the download = %d %s, want 204", status, body)
	}
	if s := store.Claim(strings.TrimPrefix(test, base+"/v1/tests/")); s.Pings != 3 || s.LatencyMs != 10 {
		t.Errorf("pings %d, latency %v ms, want 3 and 10", s.Pings, s.LatencyMs)
	}

	// Only the first ten pings count, even before the download.
	test = newTest(t, base, device)
	for range 12 {
		clock.advance(10 * time.Millisecond)
		call(t, "GET", test+"/ping", "")
	}
	if s := store.Claim(strings.TrimPrefix(test, base+"/v1/tests/")); s.Pings != 10 {
		t.Errorf("pings %d, want 10", s.Pings)
	}
}

func TestAShortOrLongUploadIsRefused(t *testing.T) {
	store, clock, base := start(t, 100_000, 1000)
	clock.tick = time.Millisecond // so the upload takes time
	tests := []struct {
		name string
		size int
		want int
	}{
		{"short", 999, http.StatusUnprocessableEntity},
		{"exact", 1000, http.StatusOK},
		{"long", 1001, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		test := newTest(t, base, device)
		status, _, body := call(t, "POST", test+"/upload", strings.Repeat("x", tt.size))
		if status != tt.want {
			t.Errorf("%s upload = %d %s, want %d", tt.name, status, body, tt.want)
		}
		s := store.Claim(strings.TrimPrefix(test, base+"/v1/tests/"))
		if s.Uploaded != (tt.want == http.StatusOK) {
			t.Errorf("%s upload: uploaded = %v", tt.name, s.Uploaded)
		}
		var got struct {
			UploadMbps float64 `json:"upload_mbps"`
		}
		if err := json.Unmarshal(body, &got); err != nil || got.UploadMbps != s.UploadMbps {
			t.Errorf("%s upload: body %s, want upload_mbps %v", tt.name, body, s.UploadMbps)
		}
		// One upload per session, so a refused one can't be retried until it reads fast.
		if status, _, body := call(t, "POST", test+"/upload", strings.Repeat("x", 1000)); status != http.StatusConflict {
			t.Errorf("%s then a second upload = %d %s, want 409", tt.name, status, body)
		}
	}
}

func TestTheThirtyFirstSessionInAnHourIsRateLimited(t *testing.T) {
	_, clock, base := start(t, 100_000, 1000)
	create := func(device string) int {
		status, _, _ := call(t, "POST", base+"/v1/tests", `{"device_id":"`+device+`"}`)
		return status
	}
	for i := range 30 {
		if status := create(device); status != http.StatusCreated {
			t.Fatalf("session %d = %d, want 201", i+1, status)
		}
		clock.advance(time.Minute)
	}
	if status := create(device); status != http.StatusTooManyRequests {
		t.Errorf("31st session = %d, want 429", status)
	}
	if status := create("7c9e6679-7425-40de-944b-e07fc1f90ae7"); status != http.StatusCreated {
		t.Errorf("another device = %d, want 201", status)
	}
	// An hour after the first session, one slot is free again.
	clock.advance(30 * time.Minute)
	if status := create(device); status != http.StatusCreated {
		t.Errorf("an hour later = %d, want 201", status)
	}
	if status := create(device); status != http.StatusTooManyRequests {
		t.Errorf("and then = %d, want 429", status)
	}
}

func TestTheTwentyFirstConcurrentTransferGetsBusy(t *testing.T) {
	// Big enough that a download nobody reads stays stuck mid-transfer.
	_, _, base := start(t, 64<<20, 1000)
	var stuck []io.ReadCloser
	for range 20 {
		resp, err := http.Get(newTest(t, base, device) + "/download") //nolint:bodyclose // held open on purpose, closed below
		if err != nil {
			t.Fatal(err)
		}
		stuck = append(stuck, resp.Body)
	}
	if status, _, body := call(t, "GET", newTest(t, base, device)+"/download", ""); status != http.StatusServiceUnavailable {
		t.Errorf("21st download = %d, want 503 (%d bytes)", status, len(body))
	}
	if status, _, body := call(t, "POST", newTest(t, base, device)+"/upload", strings.Repeat("x", 1000)); status != http.StatusServiceUnavailable {
		t.Errorf("upload during 20 downloads = %d %s, want 503", status, body)
	}

	// Hanging up frees the slots.
	for _, body := range stuck {
		if err := body.Close(); err != nil {
			t.Fatal(err)
		}
	}
	test := newTest(t, base, device)
	for deadline := time.Now().Add(5 * time.Second); ; {
		status, _, _ := call(t, "POST", test+"/upload", strings.Repeat("x", 1000))
		if status == http.StatusOK {
			break
		}
		if status != http.StatusServiceUnavailable || time.Now().After(deadline) {
			t.Fatalf("upload after hanging up = %d, want 200", status)
		}
	}
}

func TestATokenCanBeClaimedOnce(t *testing.T) {
	store, _, base := start(t, 100_000, 1000)
	token := strings.TrimPrefix(newTest(t, base, device), base+"/v1/tests/")
	if s := store.Claim(token); s == nil || s.Used {
		t.Fatalf("first claim = %+v, want an unused session", s)
	}
	if s := store.Claim(token); s == nil || !s.Used {
		t.Errorf("second claim = %+v, want a used session", s)
	}
	if s := store.Claim("feed"); s != nil {
		t.Errorf("unknown token = %+v, want nil", s)
	}
}

func TestABadBodyOrDeviceIDGetsNoSession(t *testing.T) {
	_, _, base := start(t, 100_000, 1000)
	tests := []struct {
		body string
		want int
	}{
		{`{"device_id":`, http.StatusBadRequest},
		{`{"device_id":"` + device + `","pad":"` + strings.Repeat("x", 4096) + `"}`, http.StatusBadRequest},
		{`{"device_id":"not-a-uuid"}`, http.StatusUnprocessableEntity},
		{`{}`, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		if status, _, body := call(t, "POST", base+"/v1/tests", tt.body); status != tt.want {
			t.Errorf("POST %.40s = %d %s, want %d", tt.body, status, body, tt.want)
		}
	}
}
