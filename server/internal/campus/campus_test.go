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

func TestClosedBuildingWaysBecomeBuildings(t *testing.T) {
	buildings := fixtureBuildings(t)
	want := []Building{
		{ID: 101, Name: "North Hall", Levels: 3, Outline: Ring{
			{-71.0890, 42.3380}, {-71.0880, 42.3380}, {-71.0880, 42.3390}, {-71.0890, 42.3390}, {-71.0890, 42.3380},
		}},
		{ID: 102, Outline: Ring{{-71.0870, 42.3400}, {-71.0860, 42.3400}, {-71.0865, 42.3410}, {-71.0870, 42.3400}}},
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

func TestAMultipolygonBuildingIsSkipped(t *testing.T) {
	buildings := fixtureBuildings(t)
	// Relation 201 is the building; its outer way 107 carries no tags of its own.
	for _, id := range []int64{201, 107} {
		if b, ok := buildings[id]; ok {
			t.Errorf("element %d became a building: %+v", id, b)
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
