// Package server holds the SignalMap API server. This file only checks the build setup.
package server

import (
	"runtime"
	"strings"
	"testing"
)

func TestTheServerBuildsWithGo127(t *testing.T) {
	if !strings.HasPrefix(runtime.Version(), "go1.27") {
		t.Fatalf("built with %s, want go1.27", runtime.Version())
	}
}
