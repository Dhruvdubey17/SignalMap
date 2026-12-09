// Package api serves SignalMap over HTTP. It takes the database pool, the speed test
// store, the live hub, the campus Wi-Fi ranges and the client address header, and gives back
// every route on one mux.
package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/ingest"
	"github.com/Dhruvdubey17/SignalMap/server/internal/live"
	"github.com/Dhruvdubey17/SignalMap/server/internal/reading"
	"github.com/Dhruvdubey17/SignalMap/server/internal/speedtest"
	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxBody = 4096

type handlers struct {
	pool  *pgxpool.Pool
	tests *speedtest.Store
	hub   *live.Hub
	wifi  []netip.Prefix // empty means the campus network check is off
	// ipHeader names the header a trusted proxy puts the phone's address in. Empty means the
	// connection's own address, since without a proxy any phone could send that header.
	ipHeader string
}

// Routes returns a mux serving every SignalMap route.
func Routes(pool *pgxpool.Pool, tests *speedtest.Store, hub *live.Hub, wifi []netip.Prefix, ipHeader string) *http.ServeMux {
	h := &handlers{pool: pool, tests: tests, hub: hub, wifi: wifi, ipHeader: ipHeader}
	mux := http.NewServeMux()
	tests.Register(mux)
	hub.Register(mux)
	mux.HandleFunc("POST /v1/readings", h.postReading)
	mux.HandleFunc("GET /v1/spots", h.listSpots)
	mux.HandleFunc("GET /v1/buildings", h.listBuildings)
	mux.HandleFunc("GET /healthz", h.healthz)
	return mux
}

// clientAddr is the phone's address: from the named header when a proxy sets one, otherwise
// the connection's. One that is missing or doesn't parse gives the zero Addr, which no Wi-Fi
// range contains.
func clientAddr(r *http.Request, header string) netip.Addr {
	if header != "" {
		addr, _ := netip.ParseAddr(strings.TrimSpace(r.Header.Get(header)))
		return addr
	}
	remote, _ := netip.ParseAddrPort(r.RemoteAddr)
	return remote.Addr()
}

// postReading checks a reading against its token's speed test. The token is used up
// whether the reading is accepted or not.
func (h *handlers) postReading(w http.ResponseWriter, r *http.Request) {
	var req reading.Request
	if !decodeJSON(w, r, &req) {
		return
	}
	now := time.Now().UTC()
	checked, reasons := reading.Check(req, h.tests.Claim(req.Token), clientAddr(r, h.ipHeader), h.wifi, now)
	if len(reasons) > 0 {
		reject(w, r, reasons)
		return
	}
	res, err := ingest.Save(r.Context(), h.pool, checked, now)
	if err != nil {
		slog.Error("save reading", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	if res.RetryAfter > 0 {
		slog.Info("reading rejected", "route", r.Pattern, "reasons", []string{"rate_limited"})
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": "rate_limited", "retry_after_s": int(math.Ceil(res.RetryAfter.Seconds())),
		})
		return
	}
	if len(res.Reasons) > 0 {
		reject(w, r, res.Reasons)
		return
	}
	// The spot is nil when every reading there is an outlier, so there is nothing new to show.
	if res.Spot != nil {
		if err := h.hub.Broadcast(*res.Spot); err != nil {
			slog.Error("broadcast spot", "err", err) // the reading is saved, so still answer 201
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"reading_id":    res.ReadingID,
		"download_mbps": checked.DownloadMbps,
		"upload_mbps":   checked.UploadMbps,
		"latency_ms":    checked.LatencyMs,
		"outlier":       res.Outlier,
		"spot":          res.Spot,
	})
}

// reject answers 422 with every reason, and logs the reasons and the route only.
func reject(w http.ResponseWriter, r *http.Request, reasons []string) {
	slog.Info("reading rejected", "route", r.Pattern, "reasons", reasons)
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "rejected", "reasons": reasons})
}

func (h *handlers) listSpots(w http.ResponseWriter, r *http.Request) {
	f, ok := parseFilter(r.URL.Query())
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_query")
		return
	}
	list, err := spots.List(r.Context(), h.pool, f, time.Now().UTC())
	if err != nil {
		slog.Error("list spots", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// parseFilter reads the /v1/spots query, or reports false if any parameter is bad.
// An empty parameter counts as not given.
func parseFilter(q url.Values) (spots.Filter, bool) {
	var f spots.Filter
	if v := q.Get("building"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return f, false
		}
		f.BuildingID = &id
	}
	if v := q.Get("floor"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return f, false
		}
		f.Floor = &n
	}
	if v := q.Get("min_devices"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return f, false
		}
		f.MinDevices = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return f, false
		}
		f.Limit = n
	}
	f.Sort = q.Get("sort")
	switch f.Sort {
	case "", "download", "latency", "recent":
		return f, true
	}
	return f, false
}

// building is one entry of GET /v1/buildings. Name and Levels are null when OSM doesn't say.
type building struct {
	ID      int64           `json:"id"`
	Name    *string         `json:"name"`
	Levels  *int            `json:"levels"`
	Outline json.RawMessage `json:"outline"`
}

func (h *handlers) listBuildings(w http.ResponseWriter, r *http.Request) {
	rows, err := h.pool.Query(r.Context(), `SELECT id, name, levels, ST_AsGeoJSON(outline) FROM buildings ORDER BY id`)
	if err != nil {
		slog.Error("list buildings", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[building])
	if err != nil {
		slog.Error("read buildings", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *handlers) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.pool.Ping(ctx); err != nil {
		slog.Error("healthz", "err", err)
		writeError(w, http.StatusServiceUnavailable, "database_down")
		return
	}
	w.WriteHeader(http.StatusOK)
}

// decodeJSON reads a JSON body of at most 4 KB into v, or answers 400 bad_json.
// It reads the whole body first, since a decoder can stop before the limit.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err == nil {
		err = json.Unmarshal(data, v)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_json")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status has gone out, so a failed write has nowhere left to report to.
	_ = json.NewEncoder(w).Encode(v)
}
