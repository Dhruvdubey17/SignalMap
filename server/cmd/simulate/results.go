package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
)

// counts is how the server treated one class of reading.
type counts struct {
	Readings         int            `json:"readings"` // sent, so not counting tests that broke
	Accepted         int            `json:"accepted"`
	Rejected         int            `json:"rejected"` // 422 or 429
	FlaggedOnArrival int            `json:"flagged_on_arrival"`
	FlaggedAtEnd     int            `json:"flagged_at_end"`
	Broken           int            `json:"broken"` // the test failed before a reading went out
	Reasons          map[string]int `json:"reasons"`
}

// filterResults scores each class of reading, and compares the spots' medians with the
// plain mean of every accepted reading, against the true speeds.
func filterResults(p plan, outcomes []outcome, flags map[int64]bool, list []spots.Spot) map[string]any {
	classes := map[string]*counts{}
	for _, o := range outcomes {
		c := classes[o.class]
		if c == nil {
			c = &counts{Reasons: map[string]int{}}
			classes[o.class] = c
		}
		switch {
		case o.err != "":
			c.Broken++
			continue
		case o.status == 201:
			c.Accepted++
			if o.outlier {
				c.FlaggedOnArrival++
			}
			if flags[o.id] {
				c.FlaggedAtEnd++
			}
		default:
			c.Rejected++
			for _, r := range o.reasons {
				c.Reasons[r]++
			}
		}
		c.Readings++
	}
	caught := map[string]any{"noise": share(classes["noise"].FlaggedAtEnd, classes["noise"].Readings)}
	for _, class := range []string{"off_campus", "replay", "bad_proof", "spammer", "teleport", "bad_floor"} {
		caught[class] = share(classes[class].Rejected, classes[class].Readings)
	}
	honest := classes["honest"]
	return map[string]any{
		"classes":                       classes,
		"caught_share":                  caught,
		"honest_wrongly_rejected_share": share(honest.Rejected, honest.Readings),
		"honest_wrongly_flagged_share":  share(honest.FlaggedAtEnd, honest.Readings),
		"spot_error":                    spotErrors(p, outcomes, list),
	}
}

// spotErrors is |estimate - truth| / truth for every spot the server lists with at
// least 3 devices, for its medians and for the plain mean of every accepted reading.
func spotErrors(p plan, outcomes []outcome, list []spots.Spot) map[string]any {
	accepted := map[*spot][]speeds{}
	for _, o := range outcomes {
		if o.err == "" && o.status == 201 {
			accepted[o.test.spot] = append(accepted[o.test.spot], o.got)
		}
	}
	var ours, plain [3][]float64
	for _, sp := range p.spots {
		i := slices.IndexFunc(list, func(l spots.Spot) bool {
			return l.BuildingID != nil && *l.BuildingID == sp.building && l.Floor != nil && *l.Floor == sp.floor
		})
		if i < 0 {
			continue
		}
		listed := speeds{list[i].DownloadMbps, list[i].UploadMbps, list[i].LatencyMs}
		for m := range 3 {
			sum := 0.0
			for _, got := range accepted[sp] {
				sum += got[m]
			}
			mean := sum / float64(len(accepted[sp]))
			ours[m] = append(ours[m], math.Abs(listed[m]-sp.truth[m])/sp.truth[m])
			plain[m] = append(plain[m], math.Abs(mean-sp.truth[m])/sp.truth[m])
		}
	}
	oursOut, plainOut := map[string]any{}, map[string]any{}
	for m, name := range [3]string{"download_mbps", "upload_mbps", "latency_ms"} {
		oursOut[name] = stats(ours[m], 0.5, 0.9)
		plainOut[name] = stats(plain[m], 0.5, 0.9)
	}
	return map[string]any{
		"min_devices":                 3,
		"spots":                       len(ours[0]),
		"signalmap_spot_medians":      oursOut,
		"plain_mean_of_every_reading": plainOut,
	}
}

// latencyResults times each accepted reading's trip to every live subscriber, from just
// before its POST went out to its spot message arriving.
func latencyResults(outcomes []outcome, listeners []listener, elapsed time.Duration) map[string]any {
	var trips, posts []float64
	accepted, noSpot, missing, dropped := 0, 0, 0, 0
	for _, l := range listeners {
		if l.dropped != "" {
			dropped++
		}
	}
	for _, o := range outcomes {
		if o.err != "" || o.status != 201 {
			continue
		}
		accepted++
		posts = append(posts, ms(o.took))
		if string(o.spot) == "null" {
			noSpot++ // every reading at its spot is an outlier, so nothing is broadcast
			continue
		}
		for _, l := range listeners {
			times := l.arrivals[string(o.spot)]
			i := slices.IndexFunc(times, func(at time.Time) bool { return !at.Before(o.sentAt) })
			if i < 0 {
				missing++
				continue
			}
			trips = append(trips, ms(times[i].Sub(o.sentAt)))
		}
	}
	return map[string]any{
		"where":                       "server, database and simulator all ran on this one Mac",
		"subscribers":                 len(listeners),
		"subscribers_dropped":         dropped,
		"accepted_readings":           accepted,
		"accepted_with_no_spot_sent":  noSpot,
		"reading_to_live_ms":          stats(trips, 0.5, 0.95, 0.99),
		"reading_to_live_missing":     missing,
		"post_readings_round_trip_ms": stats(posts, 0.5, 0.95),
		"accepted_per_second":         float64(accepted) / elapsed.Seconds(),
	}
}

// stats is the count and the given percentiles, named p50, p95 and so on. With no
// values it is the count alone.
func stats(values []float64, ps ...float64) map[string]any {
	out := map[string]any{"count": len(values)}
	if len(values) == 0 {
		return out
	}
	for _, p := range ps {
		out[fmt.Sprintf("p%g", p*100)] = percentile(values, p)
	}
	return out
}

// share is n / of, or null when nothing was sent, since JSON has no NaN.
func share(n, of int) any {
	if of == 0 {
		return nil
	}
	return float64(n) / float64(of)
}

func ms(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// header is what every results file starts with: how and where the run was made.
func header(s *sim, elapsed time.Duration) (map[string]any, error) {
	cpu, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output()
	if err != nil {
		return nil, fmt.Errorf("read the CPU name: %w", err)
	}
	commit, err := exec.Command("git", "describe", "--always", "--dirty").Output()
	if err != nil {
		return nil, fmt.Errorf("read the commit: %w", err)
	}
	return map[string]any{
		"synthetic": true,
		"commit":    strings.TrimSpace(string(commit)),
		"date":      time.Now().UTC().Format(time.RFC3339),
		"machine": map[string]string{
			"cpu":    strings.TrimSpace(string(cpu)),
			"goos":   runtime.GOOS,
			"goarch": runtime.GOARCH,
		},
		"seed": seed,
		"setup": map[string]any{
			"spots":            spotCount,
			"honest_devices":   honestDevices,
			"tests_per_device": testsPerDevice,
			"phones_at_once":   phonesAtOnce,
			"subscribers":      subscribers,
			"travel_mps":       travelMps,
			"download_bytes":   s.downloadBytes.Load(),
			"upload_bytes":     s.uploadBytes.Load(),
		},
		"run_seconds":  elapsed.Seconds(),
		"busy_retries": s.busy.Load(),
	}, nil
}

func writeResult(name string, head, body map[string]any) error {
	out := maps.Clone(head)
	maps.Copy(out, body)
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", name, err)
	}
	if err := os.MkdirAll(resultsDir, 0o755); err != nil {
		return fmt.Errorf("make %s: %w", resultsDir, err)
	}
	path := filepath.Join(resultsDir, name)
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	fmt.Println("wrote", path)
	return nil
}
