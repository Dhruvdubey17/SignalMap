// Command server serves the SignalMap API. It reads its settings from SIGNALMAP_*
// environment variables, opens and migrates the database, and serves until SIGINT or SIGTERM.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Dhruvdubey17/SignalMap/server/internal/api"
	"github.com/Dhruvdubey17/SignalMap/server/internal/live"
	"github.com/Dhruvdubey17/SignalMap/server/internal/speedtest"
	"github.com/Dhruvdubey17/SignalMap/server/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
}

func run() error {
	url := os.Getenv("SIGNALMAP_DATABASE_URL")
	if url == "" {
		return errors.New("SIGNALMAP_DATABASE_URL is not set")
	}
	addr := cmp.Or(os.Getenv("SIGNALMAP_ADDR"), ":8080")
	downloadBytes, err := envBytes("SIGNALMAP_DOWNLOAD_BYTES", 10_000_000)
	if err != nil {
		return err
	}
	uploadBytes, err := envBytes("SIGNALMAP_UPLOAD_BYTES", 5_000_000)
	if err != nil {
		return err
	}
	wifi, err := wifiRanges(os.Getenv("SIGNALMAP_WIFI_CIDRS"))
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := store.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	// time.Now itself, since the speed test timings need its monotonic clock.
	tests := speedtest.NewStore(time.Now, downloadBytes, uploadBytes)
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.Routes(pool, tests, live.NewHub(), wifi, os.Getenv("SIGNALMAP_CLIENT_IP_HEADER")),
		ReadHeaderTimeout: 5 * time.Second,
	}

	served := make(chan error, 1)
	go func() { served <- srv.ListenAndServe() }()
	slog.Info("serving", "addr", addr, "wifi_ranges", len(wifi))
	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

// envBytes reads a positive byte count from the named variable, or gives def when it is unset.
func envBytes(name string, def int64) (int64, error) {
	v := os.Getenv(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive whole number, got %q", name, v)
	}
	return n, nil
}

// wifiRanges parses the comma-separated campus Wi-Fi ranges. Empty turns the check off.
func wifiRanges(v string) ([]netip.Prefix, error) {
	if v == "" {
		return nil, nil
	}
	var ranges []netip.Prefix
	for _, s := range strings.Split(v, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("SIGNALMAP_WIFI_CIDRS: %w", err)
		}
		ranges = append(ranges, p.Masked())
	}
	return ranges, nil
}
