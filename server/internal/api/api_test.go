package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/live"
	"github.com/Dhruvdubey17/SignalMap/server/internal/speedtest"
	"github.com/jackc/pgx/v5/pgxpool"
)

// downServer serves every route over a database that never answers: nothing listens on port 1.
func downServer(t *testing.T) string {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://postgres@127.0.0.1:1/signalmap?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	srv := httptest.NewServer(Routes(pool, speedtest.NewStore(time.Now, 1000, 1000), live.NewHub(), nil, ""))
	t.Cleanup(srv.Close)
	return srv.URL
}

// call sends a request and returns the status and the whole body.
func call(t *testing.T, method, url, body string) (int, string) {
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
	return resp.StatusCode, string(got)
}

func TestHealthzFailsWhenTheDatabaseIsDown(t *testing.T) {
	status, body := call(t, "GET", downServer(t)+"/healthz", "")
	if status != http.StatusServiceUnavailable {
		t.Errorf("GET /healthz = %d %s, want 503", status, body)
	}
}

func TestBadQueryParametersAreBadRequests(t *testing.T) {
	base := downServer(t)
	for _, query := range []string{
		"limit=0", "limit=201", "limit=ten",
		"min_devices=0", "min_devices=-1", "min_devices=two",
		"sort=speed", "sort=DOWNLOAD",
		"building=snell", "floor=2.5",
	} {
		status, body := call(t, "GET", base+"/v1/spots?"+query, "")
		if status != http.StatusBadRequest || !strings.Contains(body, `"bad_query"`) {
			t.Errorf("GET /v1/spots?%s = %d %s, want 400 bad_query", query, status, body)
		}
	}
}

func TestOversizedJSONIsRejected(t *testing.T) {
	base := downServer(t)
	device := `"0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"`
	status, body := call(t, "POST", base+"/v1/tests", `{"device_id":`+device+`}`)
	if status != http.StatusCreated {
		t.Fatalf("POST /v1/tests = %d %s, want 201", status, body)
	}
	var created struct{ Token string }
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	padding := strings.Repeat(" ", 4096) // valid JSON, but the body is over 4 KB
	for path, small := range map[string]string{
		"/v1/tests":                             `{"device_id":` + device + `}`,
		"/v1/tests/" + created.Token + "/proof": `{"sha256":"00"}`,
		"/v1/readings":                          `{"token":"` + created.Token + `"}`,
	} {
		for _, sent := range []string{small + padding, small[:len(small)-1]} {
			status, body := call(t, "POST", base+path, sent)
			if status != http.StatusBadRequest || !strings.Contains(body, `"bad_json"`) {
				t.Errorf("POST %s with %d bytes = %d %s, want 400 bad_json", path, len(sent), status, body)
			}
		}
	}
}

func TestTheClientAddressComesFromTheNamedHeaderOnlyWhenOneIsSet(t *testing.T) {
	for _, c := range []struct {
		name, header, value, want string
	}{
		{"no header named: the connection's address, even if a header is sent", "", "129.10.4.5", "203.0.113.7"},
		{"header named: its address", "X-Real-IP", "129.10.4.5", "129.10.4.5"},
		{"header named, spaces around the address", "X-Real-IP", " 129.10.4.5 ", "129.10.4.5"},
		{"header named but missing: no address", "X-Real-IP", "", "invalid IP"},
		{"header named but not an address: no address", "X-Real-IP", "campus", "invalid IP"},
	} {
		r := httptest.NewRequest("POST", "/v1/readings", nil)
		r.RemoteAddr = "203.0.113.7:51234"
		if c.value != "" {
			r.Header.Set("X-Real-IP", c.value)
		}
		if got := clientAddr(r, c.header).String(); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
