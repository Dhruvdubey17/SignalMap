// Package campus reads the OpenStreetMap files the campus comes from. It takes the
// Nominatim GeoJSON and OSM API map.json bytes and gives back the campus outline and
// the buildings in them.
package campus

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Ring is a closed outline of [longitude, latitude] points, in GeoJSON order.
type Ring [][2]float64

// Building is one OSM building. Levels is 0 when unknown. Outline is a MultiPolygon:
// each polygon is a list of rings, the outer one first, as in ParseOutline.
type Building struct {
	ID      int64
	Name    string
	Levels  int
	Outline [][]Ring
}

// element is a node, way or relation from map.json, with only the fields we read.
type element struct {
	Type    string            `json:"type"`
	ID      int64             `json:"id"`
	Lat     float64           `json:"lat"`
	Lon     float64           `json:"lon"`
	Nodes   []int64           `json:"nodes"`
	Members []member          `json:"members"`
	Tags    map[string]string `json:"tags"`
}

// member is one entry in a relation's member list.
type member struct {
	Type string `json:"type"`
	Ref  int64  `json:"ref"`
	Role string `json:"role"`
}

// ParseBuildings returns every building way and multipolygon building relation in an
// OSM API map.json file. A relation's id is stored negative, since way and relation ids can collide.
func ParseBuildings(mapJSON []byte) ([]Building, error) {
	var file struct {
		Elements []element `json:"elements"`
	}
	if err := json.Unmarshal(mapJSON, &file); err != nil {
		return nil, fmt.Errorf("parse map.json: %w", err)
	}
	nodes := make(map[int64][2]float64)
	ways := make(map[int64][]int64)
	for _, e := range file.Elements {
		// A node off the globe is treated as missing, so its ways are skipped.
		if e.Type == "node" && onGlobe([2]float64{e.Lon, e.Lat}) {
			nodes[e.ID] = [2]float64{e.Lon, e.Lat}
		}
		if e.Type == "way" {
			ways[e.ID] = e.Nodes
		}
	}
	var buildings []Building
	for _, e := range file.Elements {
		if e.Tags["building"] == "" {
			continue
		}
		var id int64
		var refRings [][]int64
		switch {
		case e.Type == "way":
			id, refRings = e.ID, [][]int64{e.Nodes}
		case e.Type == "relation" && e.Tags["type"] == "multipolygon":
			id, refRings = -e.ID, joinRings(outerWays(e.Members, ways))
		default:
			continue
		}
		outline, ok := polygons(refRings, nodes)
		if !ok {
			continue
		}
		levels := parseLevels(e.Tags["building:levels"])
		buildings = append(buildings, Building{ID: id, Name: e.Tags["name"], Levels: levels, Outline: outline})
	}
	return buildings, nil
}

// outerWays returns the node refs of a relation's outer member ways.
// shortcut: inner rings (courtyards) are ignored, so a reading in a courtyard counts as inside the building, upgrade if a courtyard spot shows up.
func outerWays(members []member, ways map[int64][]int64) [][]int64 {
	var outer [][]int64
	for _, m := range members {
		if m.Type == "way" && m.Role == "outer" {
			outer = append(outer, ways[m.Ref])
		}
	}
	return outer
}

// joinRings joins ways end to end into closed rings of node refs, reversing a way
// drawn the other way. It returns nil if a way is missing or a ring stays open.
func joinRings(ways [][]int64) [][]int64 {
	if slices.ContainsFunc(ways, func(w []int64) bool { return len(w) < 2 }) {
		return nil
	}
	var rings [][]int64
	for len(ways) > 0 {
		ring := slices.Clone(ways[0]) // a copy, so appending never writes into a way another relation shares
		ways = ways[1:]
		for ring[0] != ring[len(ring)-1] {
			end := ring[len(ring)-1]
			i := slices.IndexFunc(ways, func(w []int64) bool { return w[0] == end || w[len(w)-1] == end })
			if i < 0 {
				return nil
			}
			next := slices.Clone(ways[i])
			ways = slices.Delete(ways, i, i+1)
			if next[0] != end {
				slices.Reverse(next)
			}
			ring = append(ring, next[1:]...)
		}
		rings = append(rings, ring)
	}
	return rings
}

// polygons turns closed rings of node refs into a MultiPolygon, one polygon per ring,
// or reports false if there are none or any ring is open or has a missing node.
func polygons(refRings [][]int64, nodes map[int64][2]float64) ([][]Ring, bool) {
	if len(refRings) == 0 {
		return nil, false
	}
	var outline [][]Ring
	for _, refs := range refRings {
		if !closed(refs) {
			return nil, false
		}
		ring, ok := lookUp(refs, nodes)
		if !ok {
			return nil, false
		}
		outline = append(outline, []Ring{ring})
	}
	return outline, true
}

// closed reports whether a way ends where it starts and has at least 4 refs, the
// fewest that make a ring with area (a triangle plus the repeated first node).
func closed(refs []int64) bool {
	return len(refs) >= 4 && refs[0] == refs[len(refs)-1]
}

// lookUp turns node refs into a ring, or reports false if any node is missing.
func lookUp(refs []int64, nodes map[int64][2]float64) (Ring, bool) {
	ring := make(Ring, len(refs))
	for i, id := range refs {
		point, ok := nodes[id]
		if !ok {
			return nil, false
		}
		ring[i] = point
	}
	return ring, true
}

// parseLevels reads a building:levels tag. OSM separates several values with ";",
// so it takes the largest whole number and returns 0 (unknown) unless that is 1 to 100.
func parseLevels(value string) int {
	largest := 0
	for part := range strings.SplitSeq(value, ";") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err == nil && n > largest {
			largest = n
		}
	}
	if largest > 100 {
		return 0
	}
	return largest
}

// ParseOutline returns the campus outline from a Nominatim lookup in GeoJSON: one
// feature whose geometry is a MultiPolygon. Each polygon is its outer ring, then any holes.
func ParseOutline(geojson []byte) ([][]Ring, error) {
	var file struct {
		Features []struct {
			Geometry struct {
				Type        string   `json:"type"`
				Coordinates [][]Ring `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(geojson, &file); err != nil {
		return nil, fmt.Errorf("parse campus outline: %w", err)
	}
	if len(file.Features) != 1 {
		return nil, fmt.Errorf("campus outline has %d features, want 1", len(file.Features))
	}
	geometry := file.Features[0].Geometry
	if geometry.Type != "MultiPolygon" || len(geometry.Coordinates) == 0 {
		return nil, fmt.Errorf("campus outline is a %s with %d parts, want a MultiPolygon", geometry.Type, len(geometry.Coordinates))
	}
	for _, polygon := range geometry.Coordinates {
		if len(polygon) == 0 {
			return nil, fmt.Errorf("campus outline has a polygon with no rings")
		}
		for _, ring := range polygon {
			if !validRing(ring) {
				return nil, fmt.Errorf("campus outline has a ring that is open, too short or off the globe")
			}
		}
	}
	return geometry.Coordinates, nil
}

// validRing reports whether a ring is closed, has at least 4 points and stays on the globe.
func validRing(ring Ring) bool {
	if len(ring) < 4 || ring[0] != ring[len(ring)-1] {
		return false
	}
	for _, point := range ring {
		if !onGlobe(point) {
			return false
		}
	}
	return true
}

// onGlobe reports whether a [longitude, latitude] point is a real place.
func onGlobe(point [2]float64) bool {
	return math.Abs(point[0]) <= 180 && math.Abs(point[1]) <= 90
}
