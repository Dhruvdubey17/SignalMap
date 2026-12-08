// Package api serves SignalMap over HTTP. It takes the database pool, the speed test
// store, the live hub and the campus Wi-Fi ranges, and gives back every route on one mux.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/live"
	"github.com/Dhruvdubey17/SignalMap/server/internal/speedtest"
	"github.com/Dhruvdubey17/SignalMap/server/internal/spots"
	"github.com/jackc/pgx/v5/pgxpool"
)

type handlers struct {
	pool  *pgxpool.Pool
	tests *speedtest.Store
	hub   *live.Hub
	wifi  []netip.Prefix // empty means the campus network check is off
}

// Routes returns a mux serving every SignalMap route.
func Routes(pool *pgxpool.Pool, tests *speedtest.Store, hub *live.Hub, wifi []netip.Prefix) *http.ServeMux {
	h := &handlers{pool: pool, tests: tests, hub: hub, wifi: wifi}
	mux := http.NewServeMux()
	tests.Register(mux)
	hub.Register(mux)
	mux.HandleFunc("GET /v1/spots", h.listSpots)
	mux.HandleFunc("GET /healthz", h.healthz)
	return mux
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

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status has gone out, so a failed write has nowhere left to report to.
	_ = json.NewEncoder(w).Encode(v)
}
