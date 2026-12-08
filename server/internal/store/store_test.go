//go:build integration

package store

import (
	"context"
	"os"
	"testing"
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
