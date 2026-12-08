package campus

import (
	"os"
	"reflect"
	"testing"
)

// fixtureBuildings parses testdata/map.json, a made-up OSM file with one way for
// each parsing rule, and returns the buildings by way id.
func fixtureBuildings(t *testing.T) map[int64]Building {
	t.Helper()
	data, err := os.ReadFile("testdata/map.json")
	if err != nil {
		t.Fatal(err)
	}
	buildings, err := ParseBuildings(data)
	if err != nil {
		t.Fatalf("ParseBuildings: %v", err)
	}
	byID := make(map[int64]Building)
	for _, b := range buildings {
		byID[b.ID] = b
	}
	return byID
}

// A way building is a MultiPolygon with one polygon, so every outline has the same shape.
func TestClosedBuildingWaysBecomeBuildings(t *testing.T) {
	buildings := fixtureBuildings(t)
	want := []Building{
		{ID: 101, Name: "North Hall", Levels: 3, Outline: [][]Ring{{{
			{-71.0890, 42.3380}, {-71.0880, 42.3380}, {-71.0880, 42.3390}, {-71.0890, 42.3390}, {-71.0890, 42.3380},
		}}}},
		{ID: 102, Outline: [][]Ring{{{{-71.0870, 42.3400}, {-71.0860, 42.3400}, {-71.0865, 42.3410}, {-71.0870, 42.3400}}}}},
	}
	for _, w := range want {
		if got := buildings[w.ID]; !reflect.DeepEqual(got, w) {
			t.Errorf("way %d = %+v, want %+v", w.ID, got, w)
		}
	}
	if _, ok := buildings[105]; ok {
		t.Error("way 105 has no building tag but became a building")
	}
}

func TestAnUnclosedWayIsSkipped(t *testing.T) {
	buildings := fixtureBuildings(t)
	for _, id := range []int64{103, 106} { // 103 ends on another node, 106 has only 3 refs
		if b, ok := buildings[id]; ok {
			t.Errorf("way %d became a building: %+v", id, b)
		}
	}
}

func TestAWayWithAMissingNodeIsSkipped(t *testing.T) {
	buildings := fixtureBuildings(t)
	for _, id := range []int64{104, 108} { // 104 names a node not in the file, 108 one at latitude 91
		if b, ok := buildings[id]; ok {
			t.Errorf("way %d became a building: %+v", id, b)
		}
	}
}

func TestAMultipolygonBuildingJoinsItsOuterWaysIntoRings(t *testing.T) {
	buildings := fixtureBuildings(t)
	// Relation 202: ways 109 and 110 meet at both ends (110 drawn the other way), and 111 is closed on its own.
	want := Building{ID: -202, Name: "Twin Hall", Levels: 4, Outline: [][]Ring{
		{{{-71.0880, 42.3360}, {-71.0870, 42.3360}, {-71.0870, 42.3365}, {-71.0880, 42.3365}, {-71.0880, 42.3360}}},
		{{{-71.0860, 42.3360}, {-71.0855, 42.3360}, {-71.0858, 42.3365}, {-71.0860, 42.3360}}},
	}}
	if got := buildings[-202]; !reflect.DeepEqual(got, want) {
		t.Errorf("relation 202 = %+v, want %+v", got, want)
	}
}

func TestARelationWhoseRingDoesNotCloseIsSkipped(t *testing.T) {
	buildings := fixtureBuildings(t)
	skipped := map[int64]string{
		-203: "its only way is open",
		-204: "its way is not in the file",
		-205: "its way names a node not in the file",
		-206: "one ring closes but the other does not",
	}
	for id, why := range skipped {
		if b, ok := buildings[id]; ok {
			t.Errorf("relation %d became a building though %s: %+v", -id, why, b)
		}
	}
}

func TestInnerRingsAreIgnored(t *testing.T) {
	buildings := fixtureBuildings(t)
	// Relation 207 is outer way 111 with a courtyard, inner way 113, inside it.
	want := [][]Ring{{{{-71.0860, 42.3360}, {-71.0855, 42.3360}, {-71.0858, 42.3365}, {-71.0860, 42.3360}}}}
	if got := buildings[-207].Outline; !reflect.DeepEqual(got, want) {
		t.Errorf("relation 207 outline = %v, want only its outer ring %v", got, want)
	}
}

func TestRelationIdsAreStoredNegative(t *testing.T) {
	buildings := fixtureBuildings(t)
	// Relation 201 has one closed outer way, 107, which carries no tags of its own.
	want := Building{ID: -201, Name: "Ring Hall", Outline: [][]Ring{{{
		{-71.0870, 42.3400}, {-71.0860, 42.3400}, {-71.0865, 42.3410}, {-71.0870, 42.3400},
	}}}}
	if got := buildings[-201]; !reflect.DeepEqual(got, want) {
		t.Errorf("relation 201 = %+v, want %+v", got, want)
	}
	for _, id := range []int64{201, 107} {
		if b, ok := buildings[id]; ok {
			t.Errorf("element %d became a building under its own id: %+v", id, b)
		}
	}
}

func TestLevelsParseTheLargestWholeNumber(t *testing.T) {
	tests := []struct {
		value string
		want  int // 0 means unknown
	}{
		{"3", 3},
		{"3;4", 4},
		{"abc", 0},
		{"0", 0},
		{"250", 0},
		{"", 0},
	}
	for _, tt := range tests {
		if got := parseLevels(tt.value); got != tt.want {
			t.Errorf("parseLevels(%q) = %d, want %d", tt.value, got, tt.want)
		}
	}
}

func TestTheCampusOutlineIsAMultiPolygon(t *testing.T) {
	data, err := os.ReadFile("testdata/campus.geojson")
	if err != nil {
		t.Fatal(err)
	}
	outline, err := ParseOutline(data)
	if err != nil {
		t.Fatalf("ParseOutline: %v", err)
	}
	if len(outline) != 2 || len(outline[0][0]) != 5 || len(outline[1][0]) != 4 {
		t.Errorf("outline = %v, want 2 polygons whose outer rings have 5 and 4 points", outline)
	}

	square := `[[-71.09,42.33],[-71.08,42.33],[-71.08,42.34],[-71.09,42.33]]`
	feature := func(geometry string) string {
		return `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":` + geometry + `}]}`
	}
	refused := map[string]string{
		"a Polygon":      feature(`{"type":"Polygon","coordinates":[` + square + `]}`),
		"a Point":        feature(`{"type":"Point","coordinates":[-71.09,42.33]}`),
		"no parts":       feature(`{"type":"MultiPolygon","coordinates":[]}`),
		"an open ring":   feature(`{"type":"MultiPolygon","coordinates":[[[[-71.09,42.33],[-71.08,42.33],[-71.08,42.34],[-71.07,42.34]]]]}`),
		"no features":    `{"type":"FeatureCollection","features":[]}`,
		"two features":   `{"type":"FeatureCollection","features":[{"geometry":{"type":"MultiPolygon","coordinates":[[` + square + `]]}},{"geometry":{"type":"MultiPolygon","coordinates":[[` + square + `]]}}]}`,
		"a point at 200": feature(`{"type":"MultiPolygon","coordinates":[[[[-71.09,42.33],[200,42.33],[-71.08,42.34],[-71.09,42.33]]]]}`),
	}
	for name, body := range refused {
		if got, err := ParseOutline([]byte(body)); err == nil {
			t.Errorf("%s: ParseOutline = %v, want an error", name, got)
		}
	}
}
