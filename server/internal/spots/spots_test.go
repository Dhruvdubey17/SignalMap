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

// row is one stored reading at an outdoor cell.
type row struct {
	device   uuid.UUID
	cellX    int
	at       time.Time
	download float64
	outlier  bool
}

func insert(t *testing.T, pool *pgxpool.Pool, rows ...row) {
	t.Helper()
	for _, r := range rows {
		_, err := pool.Exec(context.Background(), `
			INSERT INTO readings (device_id, measured_at, received_at, cell_x, cell_y, accuracy_m,
			                      download_mbps, upload_mbps, latency_ms, platform, outlier)
			VALUES ($1, $2, $2, $3, 0, 10, $4, 50, 15, 'android', $5)`,
			r.device.String(), r.at, r.cellX, r.download, r.outlier)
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
