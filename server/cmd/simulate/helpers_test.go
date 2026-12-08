package main

import (
	"testing"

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
