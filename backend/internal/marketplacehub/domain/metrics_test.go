package domain

import (
	"testing"
	"time"
)

func TestResolveMetricsDateRange_RollingAndCustom(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC) // 15:00 BRT

	t.Run("rolling 90 days", func(t *testing.T) {
		rng, err := ResolveMetricsDateRange(now, 90, "", "", 150)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rng.IsCustom || rng.Days != 90 {
			t.Fatalf("got custom=%v days=%d, want custom=false days=90", rng.IsCustom, rng.Days)
		}
		if rng.DateTo != "2026-12-15" {
			t.Fatalf("DateTo = %q, want 2026-12-15", rng.DateTo)
		}
	})

	t.Run("custom inclusive full month in BRT", func(t *testing.T) {
		rng, err := ResolveMetricsDateRange(now, 30, "2026-10-01", "2026-10-31", 150)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !rng.IsCustom || rng.Days != 31 {
			t.Fatalf("got custom=%v days=%d, want custom=true days=31", rng.IsCustom, rng.Days)
		}
		if rng.DateFrom != "2026-10-01" || rng.DateTo != "2026-10-31" {
			t.Fatalf("got %s..%s", rng.DateFrom, rng.DateTo)
		}
		wantFrom := time.Date(2026, 10, 1, 3, 0, 0, 0, time.UTC) // 00:00 BRT
		if !rng.From.Equal(wantFrom) {
			t.Fatalf("From = %v, want %v", rng.From, wantFrom)
		}
		wantTo := time.Date(2026, 11, 1, 2, 59, 59, 999000000, time.UTC) // 23:59:59.999 BRT
		if !rng.To.Equal(wantTo) {
			t.Fatalf("To = %v, want %v", rng.To, wantTo)
		}
	})

	t.Run("rejects inverted range", func(t *testing.T) {
		if _, err := ResolveMetricsDateRange(now, 30, "2026-11-10", "2026-11-01", 150); err == nil {
			t.Fatalf("expected error for inverted range")
		}
	})

	t.Run("rejects span over maxDays", func(t *testing.T) {
		if _, err := ResolveMetricsDateRange(now, 30, "2026-01-01", "2026-12-01", 150); err == nil {
			t.Fatalf("expected error for range exceeding 150 days")
		}
	})
}
