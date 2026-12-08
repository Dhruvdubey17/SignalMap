//go:build integration

package spots

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/Dhruvdubey17/SignalMap/server/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

var start = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// emptyDatabase gives a test database with no campus and no readings. The spots here are
// outdoor ones, which need no building.
func emptyDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("SIGNALMAP_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("SIGNALMAP_TEST_DATABASE_URL is not set")
	}
	pool, err := store.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(context.Background(), `TRUNCATE readings, buildings, campus`); err != nil {
		t.Fatal(err)
	}
	return pool
}

// row is one stored reading. It is outdoors unless building is set.
type row struct {
	device   uuid.UUID
	building *int64
	floor    *int
	cellX    int
	at       time.Time
	download float64
	latency  float64
	outlier  bool
}

func insert(t *testing.T, pool *pgxpool.Pool, rows ...row) {
	t.Helper()
	for _, r := range rows {
		_, err := pool.Exec(context.Background(), `
			INSERT INTO readings (device_id, measured_at, received_at, building_id, floor, cell_x, cell_y, accuracy_m,
			                      download_mbps, upload_mbps, latency_ms, platform, outlier)
			VALUES ($1, $2, $2, $3, $4, $5, 0, 10, $6, 50, $7, 'android', $8)`,
			r.device.String(), r.at, r.building, r.floor, r.cellX, r.download, r.latency, r.outlier)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestOneDeviceCountsOnceInASpotsMedian(t *testing.T) {
	pool := emptyDatabase(t)
	busy := uuid.New()
	for range 10 {
		insert(t, pool, row{device: busy, at: start, download: 10})
	}
	insert(t, pool, row{device: uuid.New(), at: start, download: 100}, row{device: uuid.New(), at: start, download: 200})

	list, err := List(context.Background(), pool, Filter{}, start)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d spots, want 1", len(list))
	}
	// Device medians 10, 100 and 200. A median over all 12 readings would say 10.
	if got := list[0]; got.DownloadMbps != 100 || got.Readings != 12 || got.Devices != 3 {
		t.Errorf("download, readings, devices = %v, %d, %d, want 100, 12, 3", got.DownloadMbps, got.Readings, got.Devices)
	}
}

func TestReadingsOlderThanFourteenDaysDropOut(t *testing.T) {
	pool := emptyDatabase(t)
	device := uuid.New()
	insert(t, pool, row{device: device, at: start, download: 10}, row{device: device, at: start.Add(48 * time.Hour), download: 20})
	tests := []struct {
		name     string
		now      time.Time
		readings int
	}{
		{"13 days after the first", start.Add(13 * 24 * time.Hour), 2},
		{"15 days after the first", start.Add(15 * 24 * time.Hour), 1},
		{"17 days after the first", start.Add(17 * 24 * time.Hour), 0},
	}
	for _, tt := range tests {
		list, err := List(context.Background(), pool, Filter{MinDevices: 1}, tt.now)
		if err != nil {
			t.Fatal(err)
		}
		readings := 0
		for _, s := range list {
			readings += s.Readings
		}
		if readings != tt.readings {
			t.Errorf("%s: %d readings count, want %d", tt.name, readings, tt.readings)
		}
	}
}

func TestFastestSpotsNeedTwoDevicesByDefault(t *testing.T) {
	pool := emptyDatabase(t)
	insert(t, pool,
		row{device: uuid.New(), cellX: 1, at: start, download: 500},
		row{device: uuid.New(), cellX: 2, at: start, download: 100},
		row{device: uuid.New(), cellX: 2, at: start, download: 100},
		row{device: uuid.New(), cellX: 3, at: start, download: 200},
		row{device: uuid.New(), cellX: 3, at: start, download: 200},
	)
	tests := []struct {
		filter Filter
		cells  []int
	}{
		{Filter{}, []int{3, 2}},
		{Filter{MinDevices: 1}, []int{1, 3, 2}},
	}
	for _, tt := range tests {
		list, err := List(context.Background(), pool, tt.filter, start)
		if err != nil {
			t.Fatal(err)
		}
		var cells []int
		for _, s := range list {
			cells = append(cells, s.Cell[0])
		}
		if !slices.Equal(cells, tt.cells) {
			t.Errorf("%+v: cells %v, want %v, fastest first", tt.filter, cells, tt.cells)
		}
	}
}

func TestSpotsFilterBySortAndLimit(t *testing.T) {
	pool := emptyDatabase(t)
	_, err := pool.Exec(context.Background(), `INSERT INTO buildings (id, name, levels, outline)
		VALUES (7, 'Test Hall', 3, ST_GeomFromText('MULTIPOLYGON(((0 0, 1 0, 1 1, 0 0)))', 4326))`)
	if err != nil {
		t.Fatal(err)
	}
	hall, first, second := int64(7), 1, 2
	// Each spot is known by its download speed: 100 and 300 inside Test Hall, 200 outdoors.
	insert(t, pool,
		row{device: uuid.New(), building: &hall, floor: &first, cellX: 1, at: start, download: 100, latency: 10},
		row{device: uuid.New(), building: &hall, floor: &second, cellX: 1, at: start.Add(time.Hour), download: 300, latency: 30},
		row{device: uuid.New(), cellX: 2, at: start.Add(2 * time.Hour), download: 200, latency: 20},
	)
	tests := []struct {
		filter Filter
		want   []float64
	}{
		{Filter{MinDevices: 1}, []float64{300, 200, 100}},
		{Filter{MinDevices: 1, Sort: "download"}, []float64{300, 200, 100}},
		{Filter{MinDevices: 1, Sort: "latency"}, []float64{100, 200, 300}},
		{Filter{MinDevices: 1, Sort: "recent"}, []float64{200, 300, 100}},
		{Filter{MinDevices: 1, Limit: 1}, []float64{300}},
		{Filter{MinDevices: 1, BuildingID: &hall}, []float64{300, 100}},
		{Filter{MinDevices: 1, BuildingID: &hall, Floor: &first}, []float64{100}},
	}
	for _, tt := range tests {
		list, err := List(context.Background(), pool, tt.filter, start.Add(3*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		var got []float64
		for _, s := range list {
			got = append(got, s.DownloadMbps)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%+v: spots %v, want %v", tt.filter, got, tt.want)
		}
	}
	if _, err := List(context.Background(), pool, Filter{Sort: "fastest"}, start); err == nil {
		t.Error("an unknown sort gave no error")
	}
}
