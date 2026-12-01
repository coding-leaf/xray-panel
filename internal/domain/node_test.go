package domain

import (
	"math"
	"testing"
)

func TestCalcTrafficByMode(t *testing.T) {
	tests := []struct {
		name       string
		up         int64
		down       int64
		mode       string
		multiplier float64
		want       int64
	}{
		{name: "both_default_multiplier", up: 100, down: 250, mode: TrafficCountModeBoth, multiplier: 1.0, want: 350},
		{name: "outbound_only", up: 100, down: 250, mode: TrafficCountModeOutbound, multiplier: 1.0, want: 100},
		{name: "max_down_wins", up: 100, down: 250, mode: TrafficCountModeMax, multiplier: 1.0, want: 250},
		{name: "max_up_wins", up: 300, down: 250, mode: TrafficCountModeMax, multiplier: 1.0, want: 300},
		{name: "unknown_mode_falls_back_to_both", up: 120, down: 80, mode: "custom", multiplier: 1.0, want: 200},
		{name: "negative_counters_clamped", up: -50, down: -10, mode: TrafficCountModeBoth, multiplier: 2.0, want: 0},
		{name: "non_positive_multiplier_defaults_to_one", up: 100, down: 50, mode: TrafficCountModeBoth, multiplier: 0, want: 150},
		{name: "negative_multiplier_defaults_to_one", up: 100, down: 50, mode: TrafficCountModeBoth, multiplier: -1.5, want: 150},
		{name: "fractional_multiplier_rounds", up: 101, down: 0, mode: TrafficCountModeOutbound, multiplier: 1.5, want: 152},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CalcTrafficByMode(tc.up, tc.down, tc.mode, tc.multiplier); got != tc.want {
				t.Fatalf("CalcTrafficByMode(%d, %d, %q, %v) = %d, want %d", tc.up, tc.down, tc.mode, tc.multiplier, got, tc.want)
			}
		})
	}
}

func TestReachedQuotaThreshold(t *testing.T) {
	const tb = int64(1024) * 1024 * 1024 * 1024
	tests := []struct {
		name  string
		used  int64
		limit int64
		pct   int
		want  bool
	}{
		{name: "zero_limit", used: 100, limit: 0, pct: 80, want: false},
		{name: "zero_pct", used: 100, limit: 100, pct: 0, want: false},
		{name: "zero_used", used: 0, limit: 100, pct: 80, want: false},
		{name: "exact_threshold", used: 80, limit: 100, pct: 80, want: true},
		{name: "just_below_threshold", used: 79, limit: 100, pct: 80, want: false},
		{name: "above_threshold", used: 96, limit: 100, pct: 95, want: true},
		{name: "large_int64_no_overflow_below", used: (math.MaxInt64 / 100) + 10, limit: math.MaxInt64 / 50, pct: 95, want: false},
		{name: "large_int64_no_overflow_reached", used: 95 * tb * 1000, limit: 100 * tb * 1000, pct: 95, want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReachedQuotaThreshold(tc.used, tc.limit, tc.pct); got != tc.want {
				t.Fatalf("ReachedQuotaThreshold(%d, %d, %d) = %v, want %v", tc.used, tc.limit, tc.pct, got, tc.want)
			}
		})
	}
}

func TestNodeRefreshSyncStatus(t *testing.T) {
	var nilNode *Node
	nilNode.RefreshSyncStatus("abc")

	t.Run("error_overrides_matching_hashes", func(t *testing.T) {
		n := &Node{LastConfigHash: "h1", LastSyncError: "reload failed"}
		n.RefreshSyncStatus("h1")
		if n.ConfigSyncStatus != NodeSyncStatusError || n.ExpectedConfigHash != "h1" {
			t.Fatalf("got status=%q expected=%q, want error/h1", n.ConfigSyncStatus, n.ExpectedConfigHash)
		}
	})

	t.Run("whitespace_error_ignored_when_hashes_match", func(t *testing.T) {
		n := &Node{LastConfigHash: "h1", LastSyncError: "   "}
		n.RefreshSyncStatus("h1")
		if n.ConfigSyncStatus != NodeSyncStatusSynced {
			t.Fatalf("got status=%q, want synced", n.ConfigSyncStatus)
		}
	})

	t.Run("empty_hashes_remain_pending", func(t *testing.T) {
		n := &Node{LastConfigHash: ""}
		n.RefreshSyncStatus("")
		if n.ConfigSyncStatus != NodeSyncStatusPending {
			t.Fatalf("got status=%q, want pending", n.ConfigSyncStatus)
		}
	})

	t.Run("mismatched_hashes_are_pending", func(t *testing.T) {
		n := &Node{LastConfigHash: "old"}
		n.RefreshSyncStatus("new")
		if n.ConfigSyncStatus != NodeSyncStatusPending {
			t.Fatalf("got status=%q, want pending", n.ConfigSyncStatus)
		}
	})
}
