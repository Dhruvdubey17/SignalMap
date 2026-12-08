// Package ingest stores a checked reading. It takes a reading.Reading and the current
// time, finds the reading's building, floor and 25 m cell with PostGIS, and gives back
// the stored reading or the reasons it was rejected, all in one transaction.
package ingest

import (
	"context"
	"fmt"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/reading"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Result is what happened to a reading. Reasons is set when it was rejected.
type Result struct {
	ReadingID int64
	Reasons   []string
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
	p, err := locate(ctx, tx, r.Lon, r.Lat)
	if err != nil {
		return Result{}, err
	}
	var reasons []string
	if !p.OnCampus {
		reasons = append(reasons, "off_campus")
	}
	reasons = append(reasons, checkFloor(p, r.Floor)...)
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
	if err := tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("commit ingest: %w", err)
	}
	return Result{ReadingID: id}, nil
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

// locate finds whether a point is on campus, the smallest building it is in, and its cell.
// EPSG:32619 is UTM zone 19N, which covers Boston, so the cells are 25 m squares.
func locate(ctx context.Context, tx pgx.Tx, lon, lat float64) (place, error) {
	var p place
	err := tx.QueryRow(ctx, `
		WITH p AS (SELECT ST_SetSRID(ST_MakePoint($1, $2), 4326) AS g)
		SELECT ST_Within(p.g, c.outline), b.id, b.levels,
		       floor(ST_X(ST_Transform(p.g, 32619)) / 25)::int,
		       floor(ST_Y(ST_Transform(p.g, 32619)) / 25)::int
		FROM p CROSS JOIN campus c
		LEFT JOIN buildings b ON ST_Contains(b.outline, p.g)
		ORDER BY ST_Area(b.outline) NULLS LAST, b.id -- equal outlines: the relation (negative id) wins
		LIMIT 1`, lon, lat).Scan(&p.OnCampus, &p.BuildingID, &p.Levels, &p.CellX, &p.CellY)
	if err != nil {
		return place{}, fmt.Errorf("locate reading (is the campus loaded?): %w", err)
	}
	return p, nil
}

const insertReading = `
INSERT INTO readings (device_id, measured_at, received_at, building_id, floor, cell_x, cell_y,
                      accuracy_m, download_mbps, upload_mbps, latency_ms, signal, platform)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id`
