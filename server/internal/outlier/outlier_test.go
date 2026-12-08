package outlier

import (
	"slices"
	"testing"
)

func TestTightClusterFlagsNothing(t *testing.T) {
	values := []float64{98, 101, 103, 99, 100, 102, 97, 104}
	got := Flag(values)
	want := make([]bool, len(values))
	if !slices.Equal(got, want) {
		t.Errorf("Flag(%v) = %v, want %v", values, got, want)
	}
}

// group is ten honest readings at one spot, spread about as much as real tests are.
func group() []Metrics {
	return []Metrics{
		{DownloadMbps: 120, UploadMbps: 60, LatencyMs: 15},
		{DownloadMbps: 95, UploadMbps: 52, LatencyMs: 17},
		{DownloadMbps: 140, UploadMbps: 71, LatencyMs: 13},
		{DownloadMbps: 110, UploadMbps: 58, LatencyMs: 16},
		{DownloadMbps: 132, UploadMbps: 66, LatencyMs: 14},
		{DownloadMbps: 101, UploadMbps: 49, LatencyMs: 18},
		{DownloadMbps: 125, UploadMbps: 63, LatencyMs: 15},
		{DownloadMbps: 88, UploadMbps: 55, LatencyMs: 19},
		{DownloadMbps: 117, UploadMbps: 61, LatencyMs: 14},
		{DownloadMbps: 128, UploadMbps: 68, LatencyMs: 16},
	}
}

func TestAReadingTwentyTimesSlowerIsFlagged(t *testing.T) {
	readings := group()
	readings[3].DownloadMbps /= 20
	got := FlagReadings(readings)
	want := make([]bool, len(readings))
	want[3] = true
	if !slices.Equal(got, want) {
		t.Errorf("FlagReadings = %v, want %v", got, want)
	}
}

func TestZeroMADFallsBackToMeanAbsoluteDeviation(t *testing.T) {
	// More than half the values sit on the median, so MAD is 0. The mean absolute
	// deviation is 33/7, which puts 11 and 12 well under 3.5 and 40 above it.
	values := []float64{10, 10, 10, 10, 11, 12, 40}
	got := Flag(values)
	want := []bool{false, false, false, false, false, false, true}
	if !slices.Equal(got, want) {
		t.Errorf("Flag(%v) = %v, want %v", values, got, want)
	}
}

func TestAllEqualValuesFlagNothing(t *testing.T) {
	values := []float64{50, 50, 50, 50, 50, 50}
	got := Flag(values)
	want := make([]bool, len(values))
	if !slices.Equal(got, want) {
		t.Errorf("Flag(%v) = %v, want %v", values, got, want)
	}
}

func TestFewerThanFiveValuesFlagNothing(t *testing.T) {
	for _, values := range [][]float64{
		nil,
		{100},
		{1, 1.1, 0.9, 100},
	} {
		got := Flag(values)
		want := make([]bool, len(values))
		if !slices.Equal(got, want) {
			t.Errorf("Flag(%v) = %v, want %v", values, got, want)
		}
	}
}

func TestHighLatencyAloneIsEnoughToFlag(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Metrics)
	}{
		{"twenty times the latency", func(m *Metrics) { m.LatencyMs *= 20 }},
		{"a twentieth of the upload", func(m *Metrics) { m.UploadMbps /= 20 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readings := group()
			tt.change(&readings[6])
			got := FlagReadings(readings)
			want := make([]bool, len(readings))
			want[6] = true
			if !slices.Equal(got, want) {
				t.Errorf("FlagReadings = %v, want %v", got, want)
			}
		})
	}
}
