// Package ingest stores a checked reading. It takes a reading.Reading and the current
// time, finds the reading's building, floor and 25 m cell with PostGIS, and in one
// transaction stores it or rejects it. It gives back the stored reading and its updated spot.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/outlier"
	"github.com/Dhruvdubey17/SignalMap/server/internal/reading"
	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Result is what happened to a reading. Reasons is set when it was rejected, and
// RetryAfter when the device is over its hourly limit. Spot is the reading's spot after
// it was saved, or nil when every reading there is an outlier.
type Result struct {
	ReadingID  int64
	Outlier    bool
	Spot       *spots.Spot
	Reasons    []string
	RetryAfter time.Duration
}

// place is where a point falls on the campus. BuildingID and Levels are nil outdoors
// and when a building's levels are unknown.
type place struct {
	OnCampus   bool
	BuildingID *int64
	Levels     *int
	CellX      int
	CellY      int
}

// Save stores a reading in its building, floor and cell. The exact position is never stored.
func Save(ctx context.Context, pool *pgxpool.Pool, r reading.Reading, now time.Time) (Result, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("begin ingest: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // does nothing once committed
	// One device's readings are saved one at a time, so the rate and travel checks see each other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, r.DeviceID.String()); err != nil {
		return Result{}, fmt.Errorf("lock device: %w", err)
	}
	retry, err := checkRate(ctx, tx, r, now)
	if err != nil {
		return Result{}, err
	}
	if retry > 0 {
		return Result{RetryAfter: retry}, nil
	}
	p, err := locate(ctx, tx, r.Lon, r.Lat, reach(r))
	if err != nil {
		return Result{}, err
	}
	var reasons []string
	if !p.OnCampus {
		reasons = append(reasons, "off_campus")
	}
	reasons = append(reasons, checkFloor(p, r.Floor)...)
	travel, err := checkTravel(ctx, tx, r, now)
	if err != nil {
		return Result{}, err
	}
	reasons = append(reasons, travel...)
	if len(reasons) > 0 {
		return Result{Reasons: reasons}, nil
	}
	floor := r.Floor
	if p.BuildingID == nil {
		floor = nil // outdoors has no floor
	}
	var id int64
	err = tx.QueryRow(ctx, insertReading, r.DeviceID.String(), r.MeasuredAt, now, p.BuildingID, floor, p.CellX, p.CellY,
		r.AccuracyM, r.DownloadMbps, r.UploadMbps, r.LatencyMs, r.Signal, r.Platform).Scan(&id)
	if err != nil {
		return Result{}, fmt.Errorf("store reading: %w", err)
	}
	flagged, err := flagOutliers(ctx, tx, id, p.BuildingID, floor, p.CellX, p.CellY, now)
	if err != nil {
		return Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("commit ingest: %w", err)
	}
	spot, err := readSpot(ctx, pool, p, floor, now)
	if err != nil {
		return Result{}, err
	}
	return Result{ReadingID: id, Outlier: flagged, Spot: spot}, nil
}

// readSpot reads back the spot a saved reading went to, or nil if it has no kept readings.
func readSpot(ctx context.Context, pool *pgxpool.Pool, p place, floor *int, now time.Time) (*spots.Spot, error) {
	cell := [2]int{p.CellX, p.CellY}
	list, err := spots.List(ctx, pool, spots.Filter{BuildingID: p.BuildingID, Floor: floor, Cell: &cell, MinDevices: 1}, now)
	if err != nil {
		return nil, err
	}
	// Outdoors the filter matches every spot in the cell, so pick the one with no building.
	i := slices.IndexFunc(list, func(s spots.Spot) bool { return (s.BuildingID == nil) == (p.BuildingID == nil) })
	if i < 0 {
		return nil, nil
	}
	return &list[i], nil
}

// flagOutliers rewrites the outlier flag of every reading in the new reading's group, so
// an early reading that looked odd can turn normal as data arrives, and returns the new
// reading's flag. The group is the spot's last 14 days, or the floor's when the spot has
// fewer than 5 readings. Outdoors there is no floor to fall back on.
// shortcut: flags are recomputed only for the group the new reading lands in, upgrade to a periodic sweep if spots go stale with wrong flags.
func flagOutliers(ctx context.Context, tx pgx.Tx, id int64, buildingID *int64, floor *int, cellX, cellY int, now time.Time) (bool, error) {
	since := now.Add(-14 * 24 * time.Hour)
	ids, metrics, err := loadGroup(ctx, tx, spotReadings, buildingID, floor, cellX, cellY, since)
	if err != nil {
		return false, err
	}
	if len(ids) < 5 && buildingID != nil {
		ids, metrics, err = loadGroup(ctx, tx, floorReadings, buildingID, floor, since)
		if err != nil {
			return false, err
		}
	}
	flags := outlier.FlagReadings(metrics)
	_, err = tx.Exec(ctx, `UPDATE readings SET outlier = f.flag
		FROM unnest($1::bigint[], $2::boolean[]) AS f(id, flag) WHERE readings.id = f.id`, ids, flags)
	if err != nil {
		return false, fmt.Errorf("store outlier flags: %w", err)
	}
	i := slices.Index(ids, id)
	return i >= 0 && flags[i], nil
}

// checkRate returns how long a device with 20 stored readings in the last hour must
// wait until its oldest one leaves the hour, or 0 when it is under the limit.
func checkRate(ctx context.Context, tx pgx.Tx, r reading.Reading, now time.Time) (time.Duration, error) {
	var count int
	var oldest *time.Time
	err := tx.QueryRow(ctx, `SELECT count(*), min(received_at) FROM readings WHERE device_id = $1 AND received_at > $2`,
		r.DeviceID.String(), now.Add(-time.Hour)).Scan(&count, &oldest)
	if err != nil {
		return 0, fmt.Errorf("count the device's readings: %w", err)
	}
	if count < 20 {
		return 0, nil
	}
	return oldest.Add(time.Hour).Sub(now), nil
}

// checkFloor returns why a floor can't be in the building, if it can't. Floors follow US
// numbering: 1 is the ground floor, -1 and -2 are basements.
func checkFloor(p place, floor *int) []string {
	if p.BuildingID == nil {
		return nil // outdoors the floor is dropped
	}
	if floor == nil {
		return []string{"floor_required"}
	}
	// With unknown levels the boundary check's -2 to 30 is the range.
	if p.Levels != nil && (*floor < -2 || *floor > *p.Levels) {
		return []string{"bad_floor"}
	}
	return nil
}

// checkTravel rejects a reading the device couldn't have reached from its previous
// reading in the last hour at 30 m/s. The previous reading is known only by its cell
// center, so 35 m of slack covers the cell and GPS error.
func checkTravel(ctx context.Context, tx pgx.Tx, r reading.Reading, now time.Time) ([]string, error) {
	var previous time.Time
	var meters float64
	err := tx.QueryRow(ctx, `
		SELECT measured_at,
		       ST_Distance(ST_SetSRID(ST_MakePoint((cell_x + 0.5) * 25, (cell_y + 0.5) * 25), 32619),
		                   ST_Transform(ST_SetSRID(ST_MakePoint($2, $3), 4326), 32619))
		FROM readings
		WHERE device_id = $1 AND received_at > $4
		ORDER BY measured_at DESC
		LIMIT 1`, r.DeviceID.String(), r.Lon, r.Lat, now.Add(-time.Hour)).Scan(&previous, &meters)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find previous reading: %w", err)
	}
	moved := meters - 35
	// moved > 0 keeps a reading measured before the previous one from failing while it stays within the slack.
	if moved > 0 && moved > 30*r.MeasuredAt.Sub(previous).Seconds() {
		return []string{"impossible_travel"}, nil
	}
	return nil, nil
}

// reach is how far outside an outline a fix may land and still count as inside: indoor GPS
// drifts past walls, and a phone that sent a floor says it's indoors. The phone uses the same rule.
func reach(r reading.Reading) float64 {
	if r.Floor == nil {
		return 0
	}
	return min(r.AccuracyM, 30)
}

// locate finds whether a point is on campus, the building it is in or nearest within reach
// meters (the smallest when several contain it), and its cell, moved onto that building.
// EPSG:32619 is UTM zone 19N, which covers Boston, so the cells are 25 m squares.
func locate(ctx context.Context, tx pgx.Tx, lon, lat, reach float64) (place, error) {
	var p place
	err := tx.QueryRow(ctx, `
		WITH p AS (SELECT ST_SetSRID(ST_MakePoint($1, $2), 4326) AS g),
		     m AS (SELECT g, ST_Transform(g, 32619) AS u FROM p)
		SELECT ST_Within(m.g, c.outline), b.id, b.levels,
		       floor(ST_X(COALESCE(ST_ClosestPoint(ST_Transform(b.outline, 32619), m.u), m.u)) / 25)::int,
		       floor(ST_Y(COALESCE(ST_ClosestPoint(ST_Transform(b.outline, 32619), m.u), m.u)) / 25)::int
		FROM m CROSS JOIN campus c
		LEFT JOIN buildings b ON ST_DWithin(ST_Transform(b.outline, 32619), m.u, $3)
		ORDER BY ST_Distance(ST_Transform(b.outline, 32619), m.u) NULLS LAST,
		         ST_Area(b.outline), b.id -- equal outlines: the relation (negative id) wins
		LIMIT 1`, lon, lat, reach).Scan(&p.OnCampus, &p.BuildingID, &p.Levels, &p.CellX, &p.CellY)
	if err != nil {
		return place{}, fmt.Errorf("locate reading (is the campus loaded?): %w", err)
	}
	return p, nil
}

// spotReadings and floorReadings load a group for flagOutliers, newest 500 first.
const spotReadings = `
SELECT id, download_mbps, upload_mbps, latency_ms FROM readings
WHERE building_id IS NOT DISTINCT FROM $1 AND floor IS NOT DISTINCT FROM $2
  AND cell_x = $3 AND cell_y = $4 AND measured_at > $5
ORDER BY measured_at DESC
LIMIT 500`

const floorReadings = `
SELECT id, download_mbps, upload_mbps, latency_ms FROM readings
WHERE building_id = $1 AND floor = $2 AND measured_at > $3
ORDER BY measured_at DESC
LIMIT 500`

// loadGroup runs one of the group queries and gives back each reading's id and metrics.
func loadGroup(ctx context.Context, tx pgx.Tx, query string, args ...any) ([]int64, []outlier.Metrics, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("load outlier group: %w", err)
	}
	var ids []int64
	var metrics []outlier.Metrics
	var id int64
	var m outlier.Metrics
	_, err = pgx.ForEachRow(rows, []any{&id, &m.DownloadMbps, &m.UploadMbps, &m.LatencyMs}, func() error {
		ids = append(ids, id)
		metrics = append(metrics, m)
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read outlier group: %w", err)
	}
	return ids, metrics, nil
}

const insertReading = `
INSERT INTO readings (device_id, measured_at, received_at, building_id, floor, cell_x, cell_y,
                      accuracy_m, download_mbps, upload_mbps, latency_ms, signal, platform)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id`
