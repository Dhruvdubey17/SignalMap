//go:build integration

package ingest

import (
	"context"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"
	"github.com/Dhruvdubey17/SignalMap/server/internal/reading"
	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
	"github.com/Dhruvdubey17/SignalMap/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Points on the fixture campus in internal/campus/testdata.
const (
	northHallLon, northHallLat = -71.0885, 42.3385 // inside North Hall (way 101, 3 levels)
	outdoorLon, outdoorLat     = -71.0870, 42.3380 // on campus, outside every building
)

var start = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// fixtureCampus gives a test database holding the fixture campus and no readings.
func fixtureCampus(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("SIGNALMAP_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("SIGNALMAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `TRUNCATE readings, buildings, campus`); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../campus/testdata/campus.geojson")
	if err != nil {
		t.Fatal(err)
	}
	outline, err := campus.ParseOutline(data)
	if err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile("../campus/testdata/map.json")
	if err != nil {
		t.Fatal(err)
	}
	buildings, err := campus.ParseBuildings(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadCampus(ctx, pool, outline, buildings, start); err != nil {
		t.Fatal(err)
	}
	return pool
}

// honest is a reading from a fresh device at a point, on the given floor.
func honest(lon, lat float64, floor *int) reading.Reading {
	return reading.Reading{
		DeviceID:     uuid.New(),
		MeasuredAt:   start,
		Lat:          lat,
		Lon:          lon,
		AccuracyM:    10,
		Floor:        floor,
		Platform:     "android",
		DownloadMbps: 100,
		UploadMbps:   50,
		LatencyMs:    15,
	}
}

func floor(n int) *int { return &n }

// stored reads back where a saved reading was put.
func stored(t *testing.T, pool *pgxpool.Pool, id int64) (building *int64, floor *int, cell [2]int) {
	t.Helper()
	err := pool.QueryRow(context.Background(), `SELECT building_id, floor, cell_x, cell_y FROM readings WHERE id = $1`, id).
		Scan(&building, &floor, &cell[0], &cell[1])
	if err != nil {
		t.Fatal(err)
	}
	return building, floor, cell
}

func TestAReadingInsideABuildingGetsItsBuildingFloorAndCell(t *testing.T) {
	pool := fixtureCampus(t)
	result, err := Save(context.Background(), pool, honest(northHallLon, northHallLat, floor(2)), start)
	if err != nil {
		t.Fatal(err)
	}
	if result.Reasons != nil {
		t.Fatalf("rejected: %v", result.Reasons)
	}
	building, gotFloor, cell := stored(t, pool, result.ReadingID)
	if building == nil || *building != 101 {
		t.Errorf("building = %v, want 101", building)
	}
	if gotFloor == nil || *gotFloor != 2 {
		t.Errorf("floor = %v, want 2", gotFloor)
	}
	// The 25 m UTM zone 19N cell PostGIS gives for this point.
	if cell != [2]int{13118, 187578} {
		t.Errorf("cell = %v, want [13118 187578]", cell)
	}
}

func TestAReadingOutsideBuildingsBecomesAnOutdoorSpot(t *testing.T) {
	pool := fixtureCampus(t)
	result, err := Save(context.Background(), pool, honest(outdoorLon, outdoorLat, floor(2)), start)
	if err != nil {
		t.Fatal(err)
	}
	if result.Reasons != nil {
		t.Fatalf("rejected: %v", result.Reasons)
	}
	building, gotFloor, _ := stored(t, pool, result.ReadingID)
	if building != nil || gotFloor != nil {
		t.Errorf("building, floor = %v, %v, want both null outdoors", building, gotFloor)
	}
}

// North Hall's east wall runs along longitude -71.0880; 0.0001 degrees there is about 8.2 m.
func TestAFixJustOutsideABuildingLandsInItOnlyWithinItsAccuracyAndAFloor(t *testing.T) {
	tests := []struct {
		name      string
		lon       float64
		accuracyM float64
		floor     *int
		indoors   bool
	}{
		{"12 m out, 15 m accuracy, a floor", -71.08785, 15, floor(2), true},
		{"12 m out, 5 m accuracy", -71.08785, 5, floor(2), false},
		{"12 m out, no floor", -71.08785, 15, nil, false},
		{"40 m out, past the 30 m cap", -71.08751, 40, floor(2), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pool := fixtureCampus(t)
			r := honest(tc.lon, northHallLat, tc.floor)
			r.AccuracyM = tc.accuracyM
			result, err := Save(context.Background(), pool, r, start)
			if err != nil {
				t.Fatal(err)
			}
			if result.Reasons != nil {
				t.Fatalf("rejected: %v", result.Reasons)
			}
			building, gotFloor, _ := stored(t, pool, result.ReadingID)
			if tc.indoors && (building == nil || *building != 101 || gotFloor == nil || *gotFloor != 2) {
				t.Errorf("building, floor = %v, %v, want North Hall floor 2", building, gotFloor)
			}
			if !tc.indoors && (building != nil || gotFloor != nil) {
				t.Errorf("building, floor = %v, %v, want both null outdoors", building, gotFloor)
			}
		})
	}
}

func TestAnOffCampusReadingIsRejected(t *testing.T) {
	pool := fixtureCampus(t)
	result, err := Save(context.Background(), pool, honest(-71.0800, 42.3400, nil), start)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Reasons, []string{"off_campus"}) {
		t.Errorf("reasons = %v, want [off_campus]", result.Reasons)
	}
	if count := readingCount(t, pool); count != 0 {
		t.Errorf("%d readings stored, want 0", count)
	}
}

func readingCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM readings`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestAFloorAboveTheBuildingsLevelsIsRejected(t *testing.T) {
	pool := fixtureCampus(t)
	tests := []struct {
		floor int
		want  []string
	}{
		{4, []string{"bad_floor"}},
		{30, []string{"bad_floor"}},
		{3, nil},
		{-2, nil},
	}
	for _, tt := range tests {
		result, err := Save(context.Background(), pool, honest(northHallLon, northHallLat, floor(tt.floor)), start)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(result.Reasons, tt.want) {
			t.Errorf("floor %d in a 3-level building: reasons = %v, want %v", tt.floor, result.Reasons, tt.want)
		}
	}
}

func TestAMissingFloorInsideABuildingIsRejected(t *testing.T) {
	pool := fixtureCampus(t)
	// North Hall has known levels, and Ring Hall (relation 201) doesn't.
	for _, point := range [][2]float64{{northHallLon, northHallLat}, {-71.0865, 42.3403}} {
		result, err := Save(context.Background(), pool, honest(point[0], point[1], nil), start)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(result.Reasons, []string{"floor_required"}) {
			t.Errorf("no floor at %v: reasons = %v, want [floor_required]", point, result.Reasons)
		}
	}
}

func TestABuildingDrawnAsBothAWayAndARelationResolvesToTheRelation(t *testing.T) {
	pool := fixtureCampus(t)
	// Way 102 and relation 201 (Ring Hall) share one outline, as Davenport Commons A does in the real data.
	result, err := Save(context.Background(), pool, honest(-71.0865, 42.3403, floor(1)), start)
	if err != nil {
		t.Fatal(err)
	}
	if result.Reasons != nil {
		t.Fatalf("rejected: %v", result.Reasons)
	}
	building, _, _ := stored(t, pool, result.ReadingID)
	if building == nil || *building != -201 {
		t.Errorf("building = %v, want -201", building)
	}
}

func TestTeleportingBetweenReadingsIsRejected(t *testing.T) {
	pool := fixtureCampus(t)
	tests := []struct {
		name  string
		after time.Duration
		want  []string
	}{
		{"355 m in 5 seconds", 5 * time.Second, []string{"impossible_travel"}},
		{"355 m in 10 minutes", 10 * time.Minute, nil},
	}
	for _, tt := range tests {
		first := honest(northHallLon, northHallLat, floor(2))
		if _, err := Save(context.Background(), pool, first, start); err != nil {
			t.Fatal(err)
		}
		second := honest(-71.0870, 42.3415, nil) // outdoors, north of North Hall
		second.DeviceID = first.DeviceID
		second.MeasuredAt = start.Add(tt.after)
		result, err := Save(context.Background(), pool, second, start.Add(tt.after))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(result.Reasons, tt.want) {
			t.Errorf("%s: reasons = %v, want %v", tt.name, result.Reasons, tt.want)
		}
	}
}

func TestTheTwentyFirstReadingInAnHourIsRateLimited(t *testing.T) {
	pool := fixtureCampus(t)
	r := honest(northHallLon, northHallLat, floor(2))
	for i := range 21 {
		now := start.Add(time.Duration(i) * time.Minute)
		r.MeasuredAt = now
		result, err := Save(context.Background(), pool, r, now)
		if err != nil {
			t.Fatal(err)
		}
		if i < 20 && (result.Reasons != nil || result.RetryAfter != 0) {
			t.Fatalf("reading %d was refused: %+v", i+1, result)
		}
		// The first reading leaves the hour 40 minutes after the 21st arrives.
		if i == 20 && result.RetryAfter != 40*time.Minute {
			t.Errorf("21st reading: retry after %v, want 40m", result.RetryAfter)
		}
	}
	if count := readingCount(t, pool); count != 20 {
		t.Errorf("%d readings stored, want 20", count)
	}
}

func TestReadingsSentAtOnceStillStopAtTwenty(t *testing.T) {
	pool := fixtureCampus(t)
	r := honest(northHallLon, northHallLat, floor(2))
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if _, err := Save(context.Background(), pool, r, start); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if count := readingCount(t, pool); count != 20 {
		t.Errorf("%d readings stored, want 20", count)
	}
}

func TestAnOutlierIsStoredButLeftOutOfTheMedian(t *testing.T) {
	pool := fixtureCampus(t)
	for _, download := range []float64{90, 95, 100, 100, 105, 110} {
		r := honest(northHallLon, northHallLat, floor(2))
		r.DownloadMbps = download
		if _, err := Save(context.Background(), pool, r, start); err != nil {
			t.Fatal(err)
		}
	}
	slow := honest(northHallLon, northHallLat, floor(2))
	slow.DownloadMbps = 5
	result, err := Save(context.Background(), pool, slow, start)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Outlier {
		t.Error("a reading 20 times slower than the rest was not flagged")
	}
	var stored bool
	if err := pool.QueryRow(context.Background(), `SELECT outlier FROM readings WHERE id = $1`, result.ReadingID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !stored {
		t.Error("the flag was not stored")
	}
	hall := int64(101)
	list, err := spots.List(context.Background(), pool, spots.Filter{BuildingID: &hall}, start)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].DownloadMbps != 100 || list[0].Readings != 6 {
		t.Errorf("spots = %+v, want one with a 100 Mbps median over 6 readings", list)
	}
}

func TestASparseSpotIsJudgedAgainstItsFloor(t *testing.T) {
	tests := []struct {
		name        string
		normal      [2]float64
		slow        [2]float64
		wantFlagged bool
	}{
		// The slow point is about 33 m north of the others, in another cell.
		{"inside North Hall", [2]float64{northHallLon, northHallLat}, [2]float64{northHallLon, 42.3388}, true},
		{"outdoors", [2]float64{outdoorLon, outdoorLat}, [2]float64{outdoorLon, 42.3383}, false},
	}
	for _, tt := range tests {
		pool := fixtureCampus(t)
		for range 5 {
			if _, err := Save(context.Background(), pool, honest(tt.normal[0], tt.normal[1], floor(2)), start); err != nil {
				t.Fatal(err)
			}
		}
		slow := honest(tt.slow[0], tt.slow[1], floor(2))
		slow.DownloadMbps = 5
		result, err := Save(context.Background(), pool, slow, start)
		if err != nil {
			t.Fatal(err)
		}
		_, _, normalCell := stored(t, pool, result.ReadingID-1)
		_, _, slowCell := stored(t, pool, result.ReadingID)
		if normalCell == slowCell {
			t.Fatalf("%s: both points are in cell %v, want two cells", tt.name, slowCell)
		}
		if result.Outlier != tt.wantFlagged {
			t.Errorf("%s: flagged = %v, want %v", tt.name, result.Outlier, tt.wantFlagged)
		}
	}
}

func TestASavedReadingComesBackWithItsUpdatedSpot(t *testing.T) {
	pool := fixtureCampus(t)
	// Both points are in cell (13119, 187578), either side of North Hall's east wall.
	inside := honest(-71.08805, northHallLat, floor(2))
	outside := honest(-71.08795, northHallLat, nil)
	outside.DownloadMbps = 40
	indoor, err := Save(context.Background(), pool, inside, start)
	if err != nil {
		t.Fatal(err)
	}
	outdoor, err := Save(context.Background(), pool, outside, start)
	if err != nil {
		t.Fatal(err)
	}
	hall := int64(101)
	tests := []struct {
		name     string
		spot     *spots.Spot
		building *int64
		download float64
	}{
		{"indoor", indoor.Spot, &hall, 100},
		{"outdoor", outdoor.Spot, nil, 40},
	}
	for _, tt := range tests {
		s := tt.spot
		if s == nil {
			t.Fatalf("%s: no spot", tt.name)
		}
		if (s.BuildingID == nil) != (tt.building == nil) || (s.BuildingID != nil && *s.BuildingID != *tt.building) {
			t.Errorf("%s: building = %v, want %v", tt.name, s.BuildingID, tt.building)
		}
		if s.Cell != [2]int{13119, 187578} || s.DownloadMbps != tt.download || s.Readings != 1 || s.Devices != 1 || !s.LastSeen.Equal(start) {
			t.Errorf("%s: spot = %+v", tt.name, *s)
		}
	}
}
