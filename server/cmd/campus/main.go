// Command campus reads the campus outline and buildings from OpenStreetMap files in
// data/osm/, downloading them first with -fetch, and loads them into the database at
// SIGNALMAP_DATABASE_URL.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"
	"github.com/Dhruvdubey17/SignalMap/server/internal/store"
)

const (
	outlineURL = "https://nominatim.openstreetmap.org/lookup?osm_ids=R3905196&format=geojson&polygon_geojson=1"
	mapURL     = "https://api.openstreetmap.org/api/0.6/map.json?bbox=-71.0937,42.3346,-71.0836,42.3433"
	userAgent  = "SignalMap/0.1 (github.com/Dhruvdubey17/SignalMap)"
	dataDir    = "../data/osm" // relative to server/, where make runs this
)

func main() {
	fetch := flag.Bool("fetch", false, "download the OSM files into data/osm/ first")
	flag.Parse()
	if err := run(*fetch); err != nil {
		slog.Error("campus", "err", err)
		os.Exit(1)
	}
}

func run(fetch bool) error {
	url := os.Getenv("SIGNALMAP_DATABASE_URL")
	if url == "" {
		return fmt.Errorf("SIGNALMAP_DATABASE_URL is not set")
	}
	outlinePath := filepath.Join(dataDir, "campus.geojson")
	mapPath := filepath.Join(dataDir, "map.json")
	if fetch {
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			return fmt.Errorf("make %s: %w", dataDir, err)
		}
		if err := download(outlineURL, outlinePath); err != nil {
			return err
		}
		time.Sleep(time.Second) // Nominatim asks for at most one request a second
		if err := download(mapURL, mapPath); err != nil {
			return err
		}
	}

	data, err := os.ReadFile(outlinePath)
	if err != nil {
		return fmt.Errorf("read campus outline (run with -fetch first): %w", err)
	}
	outline, err := campus.ParseOutline(data)
	if err != nil {
		return err
	}
	data, err = os.ReadFile(mapPath)
	if err != nil {
		return fmt.Errorf("read buildings (run with -fetch first): %w", err)
	}
	buildings, err := campus.ParseBuildings(data)
	if err != nil {
		return err
	}

	named, withLevels := 0, 0
	for _, b := range buildings {
		if b.Name != "" {
			named++
		}
		if b.Levels > 0 {
			withLevels++
		}
	}
	fmt.Printf("campus outline: %d polygons\n", len(outline))
	fmt.Printf("buildings in the bounding box: %d, named: %d, with levels: %d\n", len(buildings), named, withLevels)

	fetched, err := os.Stat(outlinePath)
	if err != nil {
		return fmt.Errorf("stat campus outline: %w", err)
	}
	ctx := context.Background()
	pool, err := store.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	kept, err := store.LoadCampus(ctx, pool, outline, buildings, fetched.ModTime().UTC())
	if err != nil {
		return err
	}
	fmt.Printf("buildings loaded on campus: %d\n", kept)
	return nil
}

// download saves one URL to a file, and writes nothing unless the whole body arrived.
func download(url, path string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build request for %s: %w", url, err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		return fmt.Errorf("get %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }() // the body is read in full below, so a close error loses nothing
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read %s: %w", url, err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
