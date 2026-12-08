package reading

import (
	"net/netip"
	"reflect"
	"testing"
	"time"
	"uuid"
)

var (
	now    = time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	device = "0b7e4c2a-5f1d-4c3e-9a8b-2d6f1e0c4b9a"
	phone  = netip.MustParseAddr("155.33.17.4")
)

func validRequest() Request {
	floor, signal := 2, 71
	return Request{
		Token:      "c0ffee",
		DeviceID:   device,
		MeasuredAt: now.Add(-30 * time.Second),
		Lat:        42.33842,
		Lon:        -71.08803,
		AccuracyM:  12,
		Floor:      &floor,
		Signal:     &signal,
		Platform:   "android",
		Network:    "wifi",
	}
}

func validSession() *Session {
	return &Session{
		DeviceID:     uuid.MustParse(device),
		ExpiresAt:    now.Add(5 * time.Minute),
		Pings:        5,
		ProofOK:      true,
		Uploaded:     true,
		DownloadMbps: 312.4,
		UploadMbps:   188,
		LatencyMs:    9.1,
	}
}

func TestAValidReadingPasses(t *testing.T) {
	got, reasons := Check(validRequest(), validSession(), phone, nil, now)
	if len(reasons) > 0 {
		t.Fatalf("reasons = %v, want none", reasons)
	}
	floor, signal := 2, 71
	want := Reading{
		DeviceID:     uuid.MustParse(device),
		MeasuredAt:   now.Add(-30 * time.Second),
		Lat:          42.33842,
		Lon:          -71.08803,
		AccuracyM:    12,
		Floor:        &floor,
		Signal:       &signal,
		Platform:     "android",
		DownloadMbps: 312.4,
		UploadMbps:   188,
		LatencyMs:    9.1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reading = %+v, want %+v", got, want)
	}
}
