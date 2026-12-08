package main

import (
	"io"
	"math"
	"slices"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"
)

// pointInPolygon reports whether a [lon, lat] point lies inside a MultiPolygon. Each
// polygon counts ray crossings over all its rings, so a point in a hole is outside.
func pointInPolygon(p [2]float64, polygons [][]campus.Ring) bool {
	for _, rings := range polygons {
		inside := false
		for _, ring := range rings {
			for i := 1; i < len(ring); i++ {
				a, b := ring[i-1], ring[i]
				if (a[1] > p[1]) != (b[1] > p[1]) && p[0] < a[0]+(p[1]-a[1])*(b[0]-a[0])/(b[1]-a[1]) {
					inside = !inside
				}
			}
		}
		if inside {
			return true
		}
	}
	return false
}

// percentile interpolates between the two nearest ranks, as Postgres's percentile_cont
// does, so the simulator's medians match the server's. values must not be empty.
func percentile(values []float64, p float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	rank := p * float64(len(sorted)-1)
	low := int(math.Floor(rank))
	if low == len(sorted)-1 {
		return sorted[low]
	}
	return sorted[low] + (rank-float64(low))*(sorted[low+1]-sorted[low])
}

// throttledReader reads from r no faster than mbps, in small chunks so the rate holds
// within a transfer and not only at its end. Each read waits until its bytes are due.
type throttledReader struct {
	r     io.Reader
	mbps  float64
	start time.Time
	n     int64
}

func (t *throttledReader) Read(p []byte) (int, error) {
	if t.start.IsZero() {
		t.start = time.Now()
	}
	n, err := t.r.Read(p[:min(len(p), 4096)])
	t.n += int64(n)
	due := time.Duration(float64(t.n) * 8 / (t.mbps * 1e6) * float64(time.Second))
	time.Sleep(time.Until(t.start.Add(due)))
	return n, err
}
