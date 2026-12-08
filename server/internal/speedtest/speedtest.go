// Package speedtest times a phone's speed test on the server. It takes the
// /v1/tests requests and gives back, per token, the latency, download and upload
// it measured itself, as a reading.Session.
package speedtest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	mathrand "math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"
	"uuid"

	"github.com/Dhruvdubey17/SignalMap/server/internal/reading"
)

const (
	sessionLife = 10 * time.Minute
	pingsAsked  = 5
	maxPings    = 10
	perHour     = 30
	maxTransfer = 20
	maxBody     = 4096
)

// Store holds the speed test sessions in memory, keyed by token.
type Store struct {
	now           func() time.Time
	downloadBytes int64
	uploadBytes   int64

	// One token per download or upload running, so the server's bandwidth is shared by at most 20.
	transfers chan struct{}

	mu       sync.Mutex
	sessions map[string]*session
}

type session struct {
	device     uuid.UUID
	created    time.Time
	seed       [32]byte
	pings      []time.Time
	downloaded bool
	firstByte  time.Time
	sum        []byte

	proofOK      bool
	downloadMbps float64

	uploadStarted bool
	uploaded      bool
	uploadMbps    float64

	used bool
}

// NewStore returns an empty store that reads the time from now.
func NewStore(now func() time.Time, downloadBytes, uploadBytes int64) *Store {
	return &Store{
		now:           now,
		downloadBytes: downloadBytes,
		uploadBytes:   uploadBytes,
		transfers:     make(chan struct{}, maxTransfer),
		sessions:      map[string]*session{},
	}
}

// Register adds the /v1/tests routes to mux.
func (st *Store) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/tests", st.create)
	mux.HandleFunc("GET /v1/tests/{token}/ping", st.ping)
	mux.HandleFunc("GET /v1/tests/{token}/download", st.download)
	mux.HandleFunc("POST /v1/tests/{token}/proof", st.proof)
	mux.HandleFunc("POST /v1/tests/{token}/upload", st.upload)
}

func (st *Store) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceID string `json:"device_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	device, err := uuid.Parse(body.DeviceID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "bad_device_id")
		return
	}
	s := &session{device: device, created: st.now()}
	tokenBytes := make([]byte, 16)
	rand.Read(tokenBytes)
	rand.Read(s.seed[:])
	token := hex.EncodeToString(tokenBytes)

	st.mu.Lock()
	recent := 0
	// shortcut: scans every session on each new one, upgrade to a per-device index if live sessions reach the tens of thousands.
	for t, old := range st.sessions {
		switch {
		case s.created.Sub(old.created) >= time.Hour:
			delete(st.sessions, t) // older than the rate window, so nothing reads it again
		case old.device == device:
			recent++
		}
	}
	limited := recent >= perHour
	if !limited {
		st.sessions[token] = s
	}
	st.mu.Unlock()
	if limited {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"token":          token,
		"download_bytes": st.downloadBytes,
		"upload_bytes":   st.uploadBytes,
		"pings":          pingsAsked,
		"expires_at":     s.created.Add(sessionLife).UTC(),
	})
}

// ping records when each ping arrived. Pings come one after another, so one in
// the same instant as the last can't be honest and would make the latency 0.
func (st *Store) ping(w http.ResponseWriter, r *http.Request) {
	arrived := st.now()
	s := st.lookup(w, r)
	if s == nil {
		return
	}
	st.mu.Lock()
	// Pings during or after the download would time the download, not the network.
	counts := !s.downloaded && len(s.pings) < maxPings
	if counts && (len(s.pings) == 0 || arrived.After(s.pings[len(s.pings)-1])) {
		s.pings = append(s.pings, arrived)
	}
	st.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// download sends the session's pseudo-random bytes once, hashing them on the way out.
func (st *Store) download(w http.ResponseWriter, r *http.Request) {
	s := st.lookup(w, r)
	if s == nil {
		return
	}
	if !st.takeTransfer(w) {
		return
	}
	defer func() { <-st.transfers }()
	st.mu.Lock()
	again := s.downloaded
	s.downloaded = true
	st.mu.Unlock()
	if again {
		writeError(w, http.StatusConflict, "download_used")
		return
	}

	// A slow phone must not hold a transfer slot forever.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(60 * time.Second)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	w.Header().Set("Content-Length", strconv.FormatInt(st.downloadBytes, 10))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	hash := sha256.New()
	firstByte := st.now()
	if _, err := io.CopyN(io.MultiWriter(w, hash), mathrand.NewChaCha8(s.seed), st.downloadBytes); err != nil {
		return // the phone went away, so the session never gets a hash and its proof fails
	}

	st.mu.Lock()
	s.firstByte = firstByte
	s.sum = hash.Sum(nil)
	st.mu.Unlock()
}

// proof checks the phone's hash of the download. The speed counts one extra
// one-way trip, so it reads slightly low and never high.
func (st *Store) proof(w http.ResponseWriter, r *http.Request) {
	arrived := st.now()
	s := st.lookup(w, r)
	if s == nil {
		return
	}
	var body struct {
		SHA256 string `json:"sha256"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	sent, err := hex.DecodeString(body.SHA256)

	st.mu.Lock()
	ok := err == nil && s.sum != nil && bytes.Equal(sent, s.sum)
	if ok {
		s.proofOK = true
		s.downloadMbps = mbps(st.downloadBytes, arrived.Sub(s.firstByte))
	}
	speed := s.downloadMbps
	st.mu.Unlock()

	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "bad_proof")
		return
	}
	writeJSON(w, http.StatusOK, map[string]float64{"download_mbps": speed})
}

// upload times exactly uploadBytes of any bytes, from handler entry to the end
// of the body. Each session gets one try.
func (st *Store) upload(w http.ResponseWriter, r *http.Request) {
	started := st.now()
	s := st.lookup(w, r)
	if s == nil {
		return
	}
	if !st.takeTransfer(w) {
		return
	}
	defer func() { <-st.transfers }()
	st.mu.Lock()
	again := s.uploadStarted
	s.uploadStarted = true
	st.mu.Unlock()
	if again {
		writeError(w, http.StatusConflict, "upload_used")
		return
	}

	// A slow phone must not hold a transfer slot forever.
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(60 * time.Second)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	n, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, st.uploadBytes))
	if err != nil || n != st.uploadBytes {
		writeError(w, http.StatusUnprocessableEntity, "bad_upload")
		return
	}
	speed := mbps(st.uploadBytes, st.now().Sub(started))

	st.mu.Lock()
	s.uploaded = true
	s.uploadMbps = speed
	st.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]float64{"upload_mbps": speed})
}

// takeTransfer reserves a transfer slot, or answers 503 busy when all are taken.
func (st *Store) takeTransfer(w http.ResponseWriter) bool {
	select {
	case st.transfers <- struct{}{}:
		return true
	default:
		writeError(w, http.StatusServiceUnavailable, "busy")
		return false
	}
}

// Claim returns what the token's speed test measured, or nil for an unknown
// token, and marks the token used: a token makes one reading, accepted or not.
func (st *Store) Claim(token string) *reading.Session {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.sessions[token]
	if s == nil {
		return nil
	}
	used := s.used
	s.used = true
	var latency time.Duration
	for i := 1; i < len(s.pings); i++ {
		if gap := s.pings[i].Sub(s.pings[i-1]); i == 1 || gap < latency {
			latency = gap
		}
	}
	return &reading.Session{
		DeviceID:     s.device,
		ExpiresAt:    s.created.Add(sessionLife),
		Used:         used,
		Pings:        len(s.pings),
		ProofOK:      s.proofOK,
		Uploaded:     s.uploaded,
		DownloadMbps: s.downloadMbps,
		UploadMbps:   s.uploadMbps,
		LatencyMs:    float64(latency) / float64(time.Millisecond),
	}
}

// lookup finds the live session for the token in the path, or answers 404 or 410.
func (st *Store) lookup(w http.ResponseWriter, r *http.Request) *session {
	st.mu.Lock()
	s := st.sessions[r.PathValue("token")]
	st.mu.Unlock()
	if s == nil {
		writeError(w, http.StatusNotFound, "unknown_token")
		return nil
	}
	if !st.now().Before(s.created.Add(sessionLife)) {
		writeError(w, http.StatusGone, "token_expired")
		return nil
	}
	return s
}

func mbps(n int64, d time.Duration) float64 {
	return float64(n) * 8 / d.Seconds() / 1e6
}

// decodeJSON reads a JSON body of at most 4 KB into v, or answers 400 bad_json.
// It reads the whole body first, since a decoder can stop before the limit.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err == nil {
		err = json.Unmarshal(data, v)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_json")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status has gone out, so a failed write has nowhere left to report to.
	_ = json.NewEncoder(w).Encode(v)
}
