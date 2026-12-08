package main

import (
	"bytes"
	"io"
	"math"
	"testing"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"
)

func TestPointInPolygon(t *testing.T) {
	square := campus.Ring{{0, 0}, {10, 0}, {10, 10}, {0, 10}, {0, 0}}
	hole := campus.Ring{{4, 4}, {6, 4}, {6, 6}, {4, 6}, {4, 4}}
	farSquare := campus.Ring{{20, 0}, {30, 0}, {30, 10}, {20, 10}, {20, 0}}
	shape := [][]campus.Ring{{square, hole}, {farSquare}}
	cases := []struct {
		name  string
		point [2]float64
		want  bool
	}{
		{"inside the first polygon", [2]float64{2, 2}, true},
		{"inside the hole", [2]float64{5, 5}, false},
		{"inside the second polygon", [2]float64{25, 5}, true},
		{"between the polygons", [2]float64{15, 5}, false},
		{"above both", [2]float64{5, 15}, false},
	}
	for _, c := range cases {
		if got := pointInPolygon(c.point, shape); got != c.want {
			t.Errorf("%s: pointInPolygon(%v) = %v, want %v", c.name, c.point, got, c.want)
		}
	}
}

func TestPercentileOfAKnownList(t *testing.T) {
	values := []float64{7, 1, 10, 3, 5, 2, 9, 4, 8, 6} // 1 to 10, out of order
	cases := []struct {
		p    float64
		want float64
	}{
		{0, 1},
		{0.5, 5.5},
		{0.9, 9.1},
		{0.95, 9.55},
		{1, 10},
	}
	for _, c := range cases {
		if got := percentile(values, c.p); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("percentile(%v) = %v, want %v", c.p, got, c.want)
		}
	}
	if values[0] != 7 {
		t.Errorf("percentile sorted the caller's slice: %v", values)
	}
	if got := percentile([]float64{42}, 0.95); got != 42 {
		t.Errorf("percentile of one value = %v, want 42", got)
	}
}

func TestThrottledReaderKeepsItsRate(t *testing.T) {
	cases := []struct {
		bytes int64
		mbps  float64
		want  time.Duration
	}{
		{100_000, 8, 100 * time.Millisecond},
		{500_000, 80, 50 * time.Millisecond},
	}
	for _, c := range cases {
		start := time.Now()
		n, err := io.Copy(io.Discard, &throttledReader{r: bytes.NewReader(make([]byte, c.bytes)), mbps: c.mbps})
		took := time.Since(start)
		if err != nil || n != c.bytes {
			t.Fatalf("read %d bytes, err %v, want %d", n, err, c.bytes)
		}
		// Sleeps never end early, so only lateness needs room.
		if took < c.want || took > c.want*3/2 {
			t.Errorf("%d bytes at %v Mbps took %v, want about %v", c.bytes, c.mbps, took, c.want)
		}
	}
}
