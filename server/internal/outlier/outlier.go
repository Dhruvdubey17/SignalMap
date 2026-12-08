// Package outlier flags readings that sit far from the rest of their group. It takes
// a slice of values and gives back which of them are outliers by modified z-score.
package outlier

import (
	"math"
	"slices"
)

// Metrics is one reading's server-timed speeds and latency.
type Metrics struct {
	DownloadMbps float64
	UploadMbps   float64
	LatencyMs    float64
}

// FlagReadings reports, for each reading, whether any of its metrics is an outlier.
// Speeds and latency spread by ratios, so the scores are taken on their logs.
func FlagReadings(readings []Metrics) []bool {
	n := len(readings)
	down, up, lat := make([]float64, n), make([]float64, n), make([]float64, n)
	for i, r := range readings {
		down[i], up[i], lat[i] = math.Log(r.DownloadMbps), math.Log(r.UploadMbps), math.Log(r.LatencyMs)
	}
	downFlags, upFlags, latFlags := Flag(down), Flag(up), Flag(lat)
	flags := make([]bool, n)
	for i := range flags {
		flags[i] = downFlags[i] || upFlags[i] || latFlags[i]
	}
	return flags
}

// Flag reports, for each value, whether its modified z-score (Iglewicz and Hoaglin,
// 1993) is above 3.5.
func Flag(values []float64) []bool {
	flags := make([]bool, len(values))
	if len(values) < 5 {
		return flags // too few to say what normal looks like
	}
	med := median(values)
	deviations := make([]float64, len(values))
	for i, v := range values {
		deviations[i] = math.Abs(v - med)
	}
	scale := median(deviations) / 0.6745
	if scale == 0 {
		// More than half the values are equal, so MAD says nothing about the rest.
		scale = 1.253314 * mean(deviations)
	}
	if scale == 0 {
		return flags // every value is the same
	}
	for i, d := range deviations {
		flags[i] = d/scale > 3.5
	}
	return flags
}

func median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func mean(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}
