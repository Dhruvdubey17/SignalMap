// Package reading checks a phone's reading at the boundary. It takes the decoded
// request body, the speed test session behind its token and the current time, and
// gives back a Reading or every reason the reading is rejected.
package reading

import (
	"net/netip"
	"slices"
	"time"
	"uuid"
)

// Request is the body of POST /v1/readings. Floor and Signal may be null.
type Request struct {
	Token      string    `json:"token"`
	DeviceID   string    `json:"device_id"`
	MeasuredAt time.Time `json:"measured_at"`
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
	AccuracyM  float64   `json:"accuracy_m"`
	Floor      *int      `json:"floor"`
	Signal     *int      `json:"signal"`
	Platform   string    `json:"platform"`
	Network    string    `json:"network"`
}

// Session is what the server recorded while timing the speed test behind a token.
type Session struct {
	DeviceID     uuid.UUID
	ExpiresAt    time.Time
	Used         bool
	Pings        int
	ProofOK      bool
	Uploaded     bool
	DownloadMbps float64
	UploadMbps   float64
	LatencyMs    float64
}

// Reading is a checked reading. The speeds and latency come from the session, never the phone.
type Reading struct {
	DeviceID     uuid.UUID
	MeasuredAt   time.Time
	Lat          float64
	Lon          float64
	AccuracyM    float64
	Floor        *int
	Signal       *int
	Platform     string
	DownloadMbps float64
	UploadMbps   float64
	LatencyMs    float64
}

// Check runs every boundary check on req and returns the reading, or every reason it fails.
// A nil session means the token is unknown.
func Check(req Request, s *Session, remote netip.Addr, wifi []netip.Prefix, now time.Time) (Reading, []string) {
	var reasons []string
	device, err := uuid.Parse(req.DeviceID)
	if err != nil {
		reasons = append(reasons, "bad_device_id")
	}
	if now.Sub(req.MeasuredAt) > 10*time.Minute {
		reasons = append(reasons, "stale")
	}
	if req.MeasuredAt.Sub(now) > time.Minute {
		reasons = append(reasons, "future")
	}
	// Written so that NaN and infinities fail too.
	if !(req.Lat >= -90 && req.Lat <= 90 && req.Lon >= -180 && req.Lon <= 180) {
		reasons = append(reasons, "bad_location")
	}
	if !(req.AccuracyM > 0 && req.AccuracyM <= 40) {
		reasons = append(reasons, "poor_accuracy")
	}
	if req.Floor != nil && (*req.Floor < -2 || *req.Floor > 30) {
		reasons = append(reasons, "bad_floor_value")
	}
	// iOS gives apps no signal value, so one arriving from iOS is forged.
	if req.Signal != nil && (*req.Signal < 0 || *req.Signal > 100 || req.Platform == "ios") {
		reasons = append(reasons, "bad_signal")
	}
	if req.Platform != "ios" && req.Platform != "android" {
		reasons = append(reasons, "bad_platform")
	}
	if req.Network != "wifi" {
		reasons = append(reasons, "not_wifi")
	}
	reasons = append(reasons, checkSession(s, device, now)...)
	// shortcut: remote is the connection's address and no X-Forwarded-For is trusted, upgrade when the server sits behind a proxy.
	inRange := func(p netip.Prefix) bool { return p.Contains(remote.Unmap()) }
	if len(wifi) > 0 && !slices.ContainsFunc(wifi, inRange) {
		reasons = append(reasons, "not_campus_network")
	}
	if len(reasons) > 0 {
		return Reading{}, reasons
	}
	return Reading{
		DeviceID:     device,
		MeasuredAt:   req.MeasuredAt,
		Lat:          req.Lat,
		Lon:          req.Lon,
		AccuracyM:    req.AccuracyM,
		Floor:        req.Floor,
		Signal:       req.Signal,
		Platform:     req.Platform,
		DownloadMbps: s.DownloadMbps,
		UploadMbps:   s.UploadMbps,
		LatencyMs:    s.LatencyMs,
	}, nil
}

// checkSession returns the reasons the token's speed test can't back this reading.
func checkSession(s *Session, device uuid.UUID, now time.Time) []string {
	if s == nil {
		return []string{"unknown_token"}
	}
	var reasons []string
	if !now.Before(s.ExpiresAt) {
		reasons = append(reasons, "token_expired")
	}
	// A token makes one reading, whether it was accepted or not.
	if s.Used {
		reasons = append(reasons, "token_used")
	}
	if s.DeviceID != device {
		reasons = append(reasons, "token_device_mismatch")
	}
	if s.Pings < 3 || !s.ProofOK || !s.Uploaded {
		reasons = append(reasons, "test_incomplete")
	}
	return reasons
}
