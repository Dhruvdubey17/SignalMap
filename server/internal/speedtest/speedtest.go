// Package speedtest times a phone's speed test on the server. It takes the
// /v1/tests requests and gives back, per token, the latency, download and upload
// it measured itself, as a reading.Session.
package speedtest

import (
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
)

const (
	sessionLife = 10 * time.Minute
	pingsAsked  = 5
	maxBody     = 4096
)

// Store holds the speed test sessions in memory, keyed by token.
type Store struct {
	now           func() time.Time
	downloadBytes int64
	uploadBytes   int64

	mu       sync.Mutex
	sessions map[string]*session
}

type session struct {
	device     uuid.UUID
	created    time.Time
	seed       [32]byte
	downloaded bool
	firstByte  time.Time
	sum        []byte
}

// NewStore returns an empty store that reads the time from now.
func NewStore(now func() time.Time, downloadBytes, uploadBytes int64) *Store {
	return &Store{
		now:           now,
		downloadBytes: downloadBytes,
		uploadBytes:   uploadBytes,
		sessions:      map[string]*session{},
	}
}

// Register adds the /v1/tests routes to mux.
func (st *Store) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/tests", st.create)
	mux.HandleFunc("GET /v1/tests/{token}/download", st.download)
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
	st.sessions[token] = s
	st.mu.Unlock()

	writeJSON(w, http.StatusCreated, map[string]any{
		"token":          token,
		"download_bytes": st.downloadBytes,
		"upload_bytes":   st.uploadBytes,
		"pings":          pingsAsked,
		"expires_at":     s.created.Add(sessionLife).UTC(),
	})
}

// download sends the session's pseudo-random bytes once, hashing them on the way out.
func (st *Store) download(w http.ResponseWriter, r *http.Request) {
	st.mu.Lock()
	s := st.sessions[r.PathValue("token")]
	if s == nil {
		st.mu.Unlock()
		writeError(w, http.StatusNotFound, "unknown_token")
		return
	}
	s.downloaded = true
	st.mu.Unlock()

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

// decodeJSON reads a small JSON body into v, or answers 400 bad_json.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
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
