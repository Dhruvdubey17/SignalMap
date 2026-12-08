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
