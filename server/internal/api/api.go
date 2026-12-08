// Package api serves SignalMap over HTTP. It takes the database pool, the speed test
// store, the live hub and the campus Wi-Fi ranges, and gives back every route on one mux.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/live"
	"github.com/Dhruvdubey17/SignalMap/server/internal/speedtest"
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
	mux.HandleFunc("GET /healthz", h.healthz)
	return mux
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
