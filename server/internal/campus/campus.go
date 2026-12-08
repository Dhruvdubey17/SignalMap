// Package campus reads the OpenStreetMap files the campus comes from. It takes the
// OSM API's map.json bytes and gives back the buildings in them.
package campus

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Ring is a closed outline of [longitude, latitude] points, in GeoJSON order.
type Ring [][2]float64

// Building is one closed OSM building way. Levels is 0 when unknown.
type Building struct {
	ID      int64
	Name    string
	Levels  int
	Outline Ring
}

// element is a node or a way from map.json, with only the fields we read.
type element struct {
	Type  string            `json:"type"`
	ID    int64             `json:"id"`
	Lat   float64           `json:"lat"`
	Lon   float64           `json:"lon"`
	Nodes []int64           `json:"nodes"`
	Tags  map[string]string `json:"tags"`
}

// ParseBuildings returns every building way in an OSM API map.json file.
func ParseBuildings(mapJSON []byte) ([]Building, error) {
	var file struct {
		Elements []element `json:"elements"`
	}
	if err := json.Unmarshal(mapJSON, &file); err != nil {
		return nil, fmt.Errorf("parse map.json: %w", err)
	}
	nodes := make(map[int64][2]float64)
	for _, e := range file.Elements {
		// A node off the globe is treated as missing, so its ways are skipped.
		if e.Type == "node" && math.Abs(e.Lat) <= 90 && math.Abs(e.Lon) <= 180 {
			nodes[e.ID] = [2]float64{e.Lon, e.Lat}
		}
	}
	// shortcut: relation (multipolygon) buildings are skipped, upgrade if a large campus building turns out to be one.
	var buildings []Building
	for _, e := range file.Elements {
		if e.Type != "way" || e.Tags["building"] == "" || !closed(e.Nodes) {
			continue
		}
		ring, ok := lookUp(e.Nodes, nodes)
		if !ok {
			continue
		}
		levels := parseLevels(e.Tags["building:levels"])
		buildings = append(buildings, Building{ID: e.ID, Name: e.Tags["name"], Levels: levels, Outline: ring})
	}
	return buildings, nil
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
