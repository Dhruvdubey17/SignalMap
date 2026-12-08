package main

import "github.com/Dhruvdubey17/SignalMap/server/internal/campus"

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
