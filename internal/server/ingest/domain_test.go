package ingest

import (
	"testing"
	"time"
)

func TestPartitionsCoverEveryAcceptableMinute(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 3, 1, 23, 59, 59, 0, time.UTC),
		time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC),
		time.Date(2027, 12, 31, 23, 59, 0, 0, time.UTC),
	} {
		covered := func(table string, at time.Time) bool {
			for _, p := range wantedPartitions(now) {
				if p.table == table && !at.Before(p.from) && at.Before(p.to) {
					return true
				}
			}
			return false
		}
		// Two hours more, in case maintenance is late.
		for at := now.Add(-maxAge); at.Before(now.Add(maxAhead + 2*time.Hour)); at = at.Add(17 * time.Minute) {
			if !covered("metrics_minute", at) || !covered("volume_metrics", at) || !covered("metrics_hour", at) {
				t.Fatalf("at %v, no partition for %v", now, at)
			}
		}
		for _, p := range wantedPartitions(now) {
			if expired(p.name(), now) {
				t.Errorf("%s would be created and deleted at once", p.name())
			}
		}
	}
}

func TestExpired(t *testing.T) {
	now := time.Date(2027, 6, 15, 10, 0, 0, 0, time.UTC)
	for name, want := range map[string]bool{
		"metrics_minute_2027_06_08": false, // ends 9 June at 00:00: less than 7 days ago
		"metrics_minute_2027_06_07": true,
		"volume_metrics_2027_06_07": true,
		"metrics_hour_2026_05":      false, // 31 May 2026 is inside 13 months
		"metrics_hour_2026_04":      true,
		"metrics_minute_old":        false,
		"users":                     false,
	} {
		if got := expired(name, now); got != want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
