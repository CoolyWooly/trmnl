package core

import (
	"testing"
	"time"
)

func TestScanDeadline(t *testing.T) {
	now := time.Date(2026, 12, 1, 20, 0, 9, 0, time.Local)
	cases := []struct {
		name     string
		nextWake time.Time
		bound    bool
		want     time.Time
	}{
		{"pairing: no deadline", now.Add(5 * time.Minute), false, time.Time{}},
		{"wake ahead: wake + grace", now.Add(296 * time.Second), true, now.Add(296*time.Second + scanGrace)},
		{"wake past: longest backoff", now.Add(-time.Minute), true, now.Add(maxDeviceSleep + scanGrace)},
		{"wake unknown: longest backoff", time.Time{}, true, now.Add(maxDeviceSleep + scanGrace)},
	}
	for _, tc := range cases {
		if got := scanDeadline(now, tc.nextWake, tc.bound); !got.Equal(tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
