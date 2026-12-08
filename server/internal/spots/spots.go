// Package spots sums up readings into spots, one per building, floor and 25 m cell. It
// takes filters and gives back each spot's medians from its last 14 days of kept readings.
package spots

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Spot is one building, floor and cell. Lat and Lon are the cell's center. BuildingID,
// Building and Floor are nil outdoors, and Signal is nil when no Android phone measured it.
type Spot struct {
	BuildingID   *int64    `json:"building_id"`
	Building     *string   `json:"building"`
	Floor        *int      `json:"floor"`
	Cell         [2]int    `json:"cell"`
	Lat          float64   `json:"lat"`
	Lon          float64   `json:"lon"`
	DownloadMbps float64   `json:"download_mbps"`
	UploadMbps   float64   `json:"upload_mbps"`
	LatencyMs    float64   `json:"latency_ms"`
	Signal       *float64  `json:"signal"`
	Readings     int       `json:"readings"`
	Devices      int       `json:"devices"`
	LastSeen     time.Time `json:"last_seen"`
}

// Filter picks which spots List gives back. A nil BuildingID or Floor matches any.
// MinDevices 0 means 2, so a single phone can't put a spot at the top of the fastest list.
type Filter struct {
	BuildingID *int64
	Floor      *int
	Cell       *[2]int // only ingest sets it, to read back the spot a reading went to
	MinDevices int
	Sort       string // "download" (the default), "latency" or "recent"
	Limit      int    // 0 means 50
}

// orderBy is the ORDER BY clause for each sort, best first.
var orderBy = map[string]string{
	"":         "s.download_mbps DESC",
	"download": "s.download_mbps DESC",
	"latency":  "s.latency_ms",
	"recent":   "s.last_seen DESC",
}

// List gives back the spots that match f, from readings measured in the 14 days before now.
func List(ctx context.Context, pool *pgxpool.Pool, f Filter, now time.Time) ([]Spot, error) {
	order, ok := orderBy[f.Sort]
	if !ok {
		return nil, fmt.Errorf("unknown sort %q", f.Sort)
	}
	if f.MinDevices == 0 {
		f.MinDevices = 2
	}
	if f.Limit == 0 {
		f.Limit = 50
	}
	var cell []int // nil matches every cell
	if f.Cell != nil {
		cell = f.Cell[:]
	}
	rows, err := pool.Query(ctx, listSpots+" ORDER BY "+order+" LIMIT $5",
		now.Add(-14*24*time.Hour), f.MinDevices, f.BuildingID, f.Floor, f.Limit, cell)
	if err != nil {
		return nil, fmt.Errorf("list spots: %w", err)
	}
	list, err := pgx.CollectRows(rows, scanSpot)
	if err != nil {
		return nil, fmt.Errorf("read spots: %w", err)
	}
	return list, nil
}

// listSpots collapses each device's kept readings at a spot to their medians first, then
// takes the median over devices, so one phone running 20 tests counts as one vote.
// List appends the ORDER BY and LIMIT.
const listSpots = `
WITH per_device AS (
  SELECT building_id, floor, cell_x, cell_y,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY download_mbps) AS download_mbps,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY upload_mbps) AS upload_mbps,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms) AS latency_ms,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY signal) AS signal,
         count(*) AS readings,
         max(measured_at) AS last_seen
  FROM readings
  WHERE NOT outlier AND measured_at > $1
    AND ($3::bigint IS NULL OR building_id = $3)
    AND ($4::int IS NULL OR floor = $4)
    AND ($6::int[] IS NULL OR (cell_x = $6[1] AND cell_y = $6[2]))
  GROUP BY building_id, floor, cell_x, cell_y, device_id
),
spot AS (
  SELECT building_id, floor, cell_x, cell_y,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY download_mbps) AS download_mbps,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY upload_mbps) AS upload_mbps,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms) AS latency_ms,
         percentile_cont(0.5) WITHIN GROUP (ORDER BY signal) AS signal,
         sum(readings)::int AS readings,
         count(*)::int AS devices,
         max(last_seen) AS last_seen
  FROM per_device
  GROUP BY building_id, floor, cell_x, cell_y
  HAVING count(*) >= $2
)
SELECT s.building_id, b.name, s.floor, s.cell_x, s.cell_y, ST_Y(c.center), ST_X(c.center),
       s.download_mbps, s.upload_mbps, s.latency_ms, s.signal, s.readings, s.devices, s.last_seen
FROM spot s
LEFT JOIN buildings b ON b.id = s.building_id
CROSS JOIN LATERAL (SELECT ST_Transform(ST_SetSRID(
  ST_MakePoint((s.cell_x + 0.5) * 25, (s.cell_y + 0.5) * 25), 32619), 4326) AS center) c`

func scanSpot(row pgx.CollectableRow) (Spot, error) {
	var s Spot
	err := row.Scan(&s.BuildingID, &s.Building, &s.Floor, &s.Cell[0], &s.Cell[1], &s.Lat, &s.Lon,
		&s.DownloadMbps, &s.UploadMbps, &s.LatencyMs, &s.Signal, &s.Readings, &s.Devices, &s.LastSeen)
	s.LastSeen = s.LastSeen.UTC()
	return s, err
}
