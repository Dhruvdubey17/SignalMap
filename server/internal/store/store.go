// Package store opens the database and loads the campus into it. It takes a database
// URL and gives back a connection pool with the embedded migrations applied.
package store

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open connects to the database and applies every migration it hasn't seen yet.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// migrate applies the numbered migration files in order, each in its own transaction.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version int PRIMARY KEY)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql") // sorted, and the numbers are zero-padded
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	for _, name := range names {
		version, err := strconv.Atoi(strings.SplitN(path.Base(name), "_", 2)[0])
		if err != nil {
			return fmt.Errorf("migration %s has no number: %w", name, err)
		}
		if err := apply(ctx, pool, version, name); err != nil {
			return err
		}
	}
	return nil
}

// apply runs one migration file unless its version is already recorded.
func apply(ctx context.Context, pool *pgxpool.Pool, version int, name string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", version, err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // does nothing once committed
	// Recording the version first makes a second server wait here instead of running the file twice.
	tag, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING`, version)
	if err != nil {
		return fmt.Errorf("record migration %d: %w", version, err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	sql, err := migrations.ReadFile(name)
	if err != nil {
		return fmt.Errorf("read migration %d: %w", version, err)
	}
	if _, err := tx.Exec(ctx, string(sql)); err != nil {
		return fmt.Errorf("run migration %d: %w", version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration %d: %w", version, err)
	}
	return nil
}

// LoadCampus replaces the campus outline and every building in one transaction,
// keeping only buildings that lie on the campus, and returns how many it kept.
// shortcut: deleting buildings fails once readings point at them, upgrade to an upsert when the campus is reloaded after readings arrive.
func LoadCampus(ctx context.Context, pool *pgxpool.Pool, outline [][]campus.Ring, buildings []campus.Building, fetchedAt time.Time) (int, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin campus load: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // does nothing once committed
	if _, err := tx.Exec(ctx, `DELETE FROM buildings`); err != nil {
		return 0, fmt.Errorf("clear buildings: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM campus`); err != nil {
		return 0, fmt.Errorf("clear campus: %w", err)
	}
	geojson, err := json.Marshal(multiPolygon{"MultiPolygon", outline})
	if err != nil {
		return 0, fmt.Errorf("write campus outline: %w", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO campus (id, outline, fetched_at)
		VALUES (1, ST_SetSRID(ST_GeomFromGeoJSON($1), 4326), $2)`, geojson, fetchedAt)
	if err != nil {
		return 0, fmt.Errorf("store campus outline: %w", err)
	}
	kept := 0
	for _, b := range buildings {
		geojson, err := json.Marshal(multiPolygon{"MultiPolygon", b.Outline})
		if err != nil {
			return 0, fmt.Errorf("write building %d: %w", b.ID, err)
		}
		tag, err := tx.Exec(ctx, insertBuilding, b.ID, b.Name, b.Levels, geojson)
		if err != nil {
			return 0, fmt.Errorf("store building %d: %w", b.ID, err)
		}
		kept += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit campus load: %w", err)
	}
	return kept, nil
}

// insertBuilding stores a building only if a point on its surface is on the campus.
// An empty name and unknown levels (0) are stored as NULL.
const insertBuilding = `
INSERT INTO buildings (id, name, levels, outline)
SELECT $1, NULLIF($2, ''), NULLIF($3, 0), b.outline
FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON($4), 4326) AS outline) b, campus c
WHERE ST_Within(ST_PointOnSurface(b.outline), c.outline)`

// multiPolygon is a GeoJSON MultiPolygon geometry.
type multiPolygon struct {
	Type        string          `json:"type"`
	Coordinates [][]campus.Ring `json:"coordinates"`
}
