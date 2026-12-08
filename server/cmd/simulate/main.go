// Command simulate plays synthetic phones against a running SignalMap server and the
// campus in its database, and writes what it measured to results/filter.json and
// results/latency.json. It needs a freshly started server and an empty readings table.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"time"
	"uuid"

	"github.com/Dhruvdubey17/SignalMap/server/internal/campus"
	"github.com/jackc/pgx/v5"
)

const (
	serverURL      = "http://localhost:8080"
	resultsDir     = "../results" // relative to server/, where make runs this
	seed           = 1
	spotCount      = 60
	honestDevices  = 150
	testsPerDevice = 10
	phonesAtOnce   = 32
	subscribers    = 50
	// Honest phones move between spots at a third of the travel check's 30 m/s, so none
	// of them teleports, and the run still takes minutes rather than an hour of walking.
	travelMps = 10.0
)

// Indexes into speeds.
const (
	download = iota
	upload
	latency
)

// speeds is download and upload in Mbps and latency in ms.
type speeds [3]float64

// building is a campus building as loaded in the database. Levels is 0 when unknown.
type building struct {
	id      int64
	levels  int
	outline [][]campus.Ring
}

// spot is a place phones test at: a point inside one building, a floor, and the true
// speeds the simulated network runs at there.
type spot struct {
	building int64
	levels   int
	lon, lat float64
	floor    int
	truth    speeds
}

// test is one speed test and the reading sent after it.
type test struct {
	class     string // what kind of reading it is, to score how the server treated it
	device    uuid.UUID
	spot      *spot
	lon, lat  float64 // where the phone says it is
	floor     *int
	speeds    speeds        // what the phone's network runs at during this test
	wrongHash string        // sent as the proof instead of the real hash, when set
	replay    bool          // send the reading a second time, with its used token
	wait      time.Duration // before the test, for the trip from the last spot
}

// plan is every phone the run plays. A phone runs its tests in order. A teleport pair
// runs both speed tests, then sends the two readings 5 seconds apart.
type plan struct {
	spots     []*spot
	phones    [][]*test
	teleports [][2]*test
}

func main() {
	if err := run(); err != nil {
		slog.Error("simulate", "err", err)
		os.Exit(1)
	}
}

func run() error {
	url := os.Getenv("SIGNALMAP_DATABASE_URL")
	if url == "" {
		return errors.New("SIGNALMAP_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = db.Close(ctx) }() // the run is over by then, so a close error loses nothing
	var stored int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM readings`).Scan(&stored); err != nil {
		return fmt.Errorf("count readings: %w", err)
	}
	if stored > 0 {
		return fmt.Errorf("the readings table holds %d rows: empty it and restart the server first", stored)
	}
	outline, buildings, err := loadCampus(ctx, db)
	if err != nil {
		return err
	}
	p, err := makePlan(rand.New(rand.NewPCG(seed, seed)), outline, buildings)
	if err != nil {
		return err
	}

	s := newSim()
	listening, stop := context.WithCancel(ctx)
	defer stop()
	heard := make(chan listener, subscribers)
	for range subscribers {
		if err := listen(listening, heard); err != nil {
			return err
		}
	}
	slog.Info("playing", "spots", len(p.spots), "phones", len(p.phones), "teleport_pairs", len(p.teleports))
	started := time.Now()
	s.play(p)
	elapsed := time.Since(started)
	time.Sleep(2 * time.Second) // let the last live messages arrive
	stop()
	listeners := make([]listener, subscribers)
	for i := range listeners {
		listeners[i] = <-heard
	}

	flags, err := loadFlags(ctx, db)
	if err != nil {
		return err
	}
	list, err := s.getSpots()
	if err != nil {
		return err
	}
	head, err := header(s, elapsed)
	if err != nil {
		return err
	}
	if err := writeResult("filter.json", head, filterResults(p, s.outcomes, flags, list)); err != nil {
		return err
	}
	return writeResult("latency.json", head, latencyResults(s.outcomes, listeners, elapsed))
}

// loadCampus reads the campus outline and every building from the database, so the
// simulator plays on exactly the campus the server checks against.
func loadCampus(ctx context.Context, db *pgx.Conn) ([][]campus.Ring, []building, error) {
	var outlineJSON []byte
	if err := db.QueryRow(ctx, `SELECT ST_AsGeoJSON(outline) FROM campus`).Scan(&outlineJSON); err != nil {
		return nil, nil, fmt.Errorf("load campus outline (run make campus first): %w", err)
	}
	outline, err := multiPolygon(outlineJSON)
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.Query(ctx, `SELECT id, coalesce(levels, 0), ST_AsGeoJSON(outline) FROM buildings ORDER BY id`)
	if err != nil {
		return nil, nil, fmt.Errorf("load buildings: %w", err)
	}
	var buildings []building
	var b building
	var shape []byte
	_, err = pgx.ForEachRow(rows, []any{&b.id, &b.levels, &shape}, func() error {
		var parseErr error
		b.outline, parseErr = multiPolygon(shape)
		buildings = append(buildings, b)
		return parseErr
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read buildings: %w", err)
	}
	return outline, buildings, nil
}

func multiPolygon(geojson []byte) ([][]campus.Ring, error) {
	var g struct {
		Coordinates [][]campus.Ring `json:"coordinates"`
	}
	if err := json.Unmarshal(geojson, &g); err != nil {
		return nil, fmt.Errorf("parse outline: %w", err)
	}
	return g.Coordinates, nil
}

// makePlan draws every spot, device and test up front from one seeded source, so a run
// plays the same phones whatever order the server answers them in.
func makePlan(rng *rand.Rand, outline [][]campus.Ring, buildings []building) (plan, error) {
	var p plan
	var err error
	p.spots, err = pickSpots(rng, outline, buildings)
	if err != nil {
		return p, err
	}
	randomSpot := func() *spot { return p.spots[rng.IntN(len(p.spots))] }

	// Honest devices, with 5% of their tests at a twentieth of the speed (noise).
	var honest []*test
	for range honestDevices {
		device := newDevice(rng)
		var tests []*test
		for i := range testsPerDevice {
			t := newTest(rng, "honest", device, randomSpot())
			if rng.Float64() < 0.05 {
				t.class = "noise"
				t.speeds[download] /= 20
				t.speeds[upload] /= 20
			}
			if i > 0 {
				t.wait = travelTime(tests[i-1].spot, t.spot)
			}
			tests = append(tests, t)
		}
		honest = append(honest, tests...)
		p.phones = append(p.phones, tests)
	}
	for _, i := range rng.Perm(len(honest))[:40] {
		honest[i].replay = true
	}

	for range 40 {
		t := newTest(rng, "off_campus", newDevice(rng), randomSpot())
		t.lat += 2000 / 111_320.0 // 2 km north
		t.floor = nil
		p.phones = append(p.phones, []*test{t})
	}
	for range 40 {
		t := newTest(rng, "bad_proof", newDevice(rng), randomSpot())
		t.wrongHash = fmt.Sprintf("%016x%016x%016x%016x", rng.Uint64(), rng.Uint64(), rng.Uint64(), rng.Uint64())
		p.phones = append(p.phones, []*test{t})
	}

	spammer, home := newDevice(rng), randomSpot()
	var spam []*test
	for i := range 60 {
		class := "spammer"
		if i < 20 {
			class = "spammer_allowed" // the hourly limit lets the first 20 through
		}
		spam = append(spam, newTest(rng, class, spammer, home))
	}
	p.phones = append(p.phones, spam)

	for range 20 {
		device := newDevice(rng)
		from, to := farPair(rng, p.spots)
		if to == nil {
			return p, errors.New("no two spots are 500 m apart, so teleports can't be played")
		}
		p.teleports = append(p.teleports, [2]*test{newTest(rng, "teleport_first", device, from), newTest(rng, "teleport", device, to)})
	}

	low := lowBuildingSpot(p.spots)
	if low == nil {
		return p, errors.New("no spot is in a building with known levels under 10, so bad floors can't be played")
	}
	for range 30 {
		t := newTest(rng, "bad_floor", newDevice(rng), low)
		floor := 25
		t.floor = &floor
		p.phones = append(p.phones, []*test{t})
	}
	return p, nil
}

// pickSpots takes one point in each of spotCount random buildings, with a random floor
// in range. A point must lie on campus and inside exactly one building, so the server
// files it under the building the simulator chose.
func pickSpots(rng *rand.Rand, outline [][]campus.Ring, buildings []building) ([]*spot, error) {
	var picked []*spot
	for _, i := range rng.Perm(len(buildings)) {
		b := buildings[i]
		lon, lat, ok := pointInside(rng, b, outline, buildings)
		if !ok {
			continue
		}
		picked = append(picked, &spot{
			building: b.id,
			levels:   b.levels,
			lon:      lon,
			lat:      lat,
			floor:    1 + rng.IntN(cmp.Or(b.levels, 5)), // unknown levels: one of the first 5 floors
			truth: speeds{
				min(max(lognormal(rng, 120, 0.8), 5), 900),
				min(max(lognormal(rng, 60, 0.8), 5), 900),
				lognormal(rng, 15, 0.5),
			},
		})
		if len(picked) == spotCount {
			return picked, nil
		}
	}
	return nil, fmt.Errorf("only %d of %d buildings have a usable point, want %d", len(picked), len(buildings), spotCount)
}

// pointInside draws points in the building's bounding box until one is inside it, on
// campus and inside no other building, or gives up after 100 tries.
func pointInside(rng *rand.Rand, b building, outline [][]campus.Ring, buildings []building) (float64, float64, bool) {
	west, south, east, north := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, polygon := range b.outline {
		for _, p := range polygon[0] {
			west, east = min(west, p[0]), max(east, p[0])
			south, north = min(south, p[1]), max(north, p[1])
		}
	}
	for range 100 {
		p := [2]float64{west + rng.Float64()*(east-west), south + rng.Float64()*(north-south)}
		if !pointInPolygon(p, b.outline) || !pointInPolygon(p, outline) {
			continue
		}
		inside := 0
		for _, other := range buildings {
			if pointInPolygon(p, other.outline) {
				inside++
			}
		}
		if inside == 1 {
			return p[0], p[1], true
		}
	}
	return 0, 0, false
}

// newTest is a test at the spot, at the spot's true speeds with the lognormal noise
// (sigma 0.25) every real test has.
func newTest(rng *rand.Rand, class string, device uuid.UUID, at *spot) *test {
	t := &test{class: class, device: device, spot: at, lon: at.lon, lat: at.lat, floor: &at.floor}
	for i, v := range at.truth {
		t.speeds[i] = lognormal(rng, v, 0.25)
	}
	return t
}

// newDevice draws a version 4 UUID from the seeded source, so devices repeat between runs.
func newDevice(rng *rand.Rand) uuid.UUID {
	var u uuid.UUID
	for i := range u {
		u[i] = byte(rng.Uint32())
	}
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return u
}

func lognormal(rng *rand.Rand, median, sigma float64) float64 {
	return median * math.Exp(sigma*rng.NormFloat64())
}

// meters is the distance between two spots, flat-earth, which is close enough across a campus.
func meters(a, b *spot) float64 {
	const perDegree = 111_320.0
	return math.Hypot((b.lon-a.lon)*perDegree*math.Cos(a.lat*math.Pi/180), (b.lat-a.lat)*perDegree)
}

func travelTime(from, to *spot) time.Duration {
	return time.Duration(meters(from, to) / travelMps * float64(time.Second))
}

// farPair draws two spots at least 500 m apart, or nils if no such pair exists.
func farPair(rng *rand.Rand, all []*spot) (*spot, *spot) {
	for _, i := range rng.Perm(len(all)) {
		for _, j := range rng.Perm(len(all)) {
			if meters(all[i], all[j]) >= 500 {
				return all[i], all[j]
			}
		}
	}
	return nil, nil
}

// lowBuildingSpot is the first spot in a building with known levels under 10, or nil.
func lowBuildingSpot(all []*spot) *spot {
	for _, s := range all {
		if s.levels > 0 && s.levels < 10 {
			return s
		}
	}
	return nil
}

func loadFlags(ctx context.Context, db *pgx.Conn) (map[int64]bool, error) {
	rows, err := db.Query(ctx, `SELECT id, outlier FROM readings`)
	if err != nil {
		return nil, fmt.Errorf("load flags: %w", err)
	}
	flags := map[int64]bool{}
	var id int64
	var flagged bool
	_, err = pgx.ForEachRow(rows, []any{&id, &flagged}, func() error {
		flags[id] = flagged
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read flags: %w", err)
	}
	return flags, nil
}
