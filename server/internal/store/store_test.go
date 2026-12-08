//go:build integration

package store

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// cleanDatabase drops everything in the test database, so the migrations start from nothing.
func cleanDatabase(t *testing.T) string {
	t.Helper()
	url := os.Getenv("SIGNALMAP_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("SIGNALMAP_TEST_DATABASE_URL is not set")
	}
	pool, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	return url
}

func TestMigrationsRunTwiceWithoutError(t *testing.T) {
	url := cleanDatabase(t)
	for range 2 {
		pool, err := Open(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		pool.Close()
	}
	pool, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var tables int
	err = pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name IN ('campus', 'buildings', 'readings')`).Scan(&tables)
	if err != nil {
		t.Fatal(err)
	}
	if tables != 3 {
		t.Errorf("found %d of the 3 tables", tables)
	}
}

func TestNoColumnHoldsTheExactPosition(t *testing.T) {
	url := cleanDatabase(t)
	pool, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rows, err := pool.Query(context.Background(), `SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'readings' ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	// Only the building, floor and 25 m cell say where a reading was taken.
	want := []string{"id", "device_id", "measured_at", "received_at", "building_id", "floor", "cell_x", "cell_y",
		"accuracy_m", "download_mbps", "upload_mbps", "latency_ms", "signal", "platform", "outlier"}
	if !slices.Equal(columns, want) {
		t.Errorf("readings has columns %v, want %v", columns, want)
	}
}
