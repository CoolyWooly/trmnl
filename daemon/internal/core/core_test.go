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

func TestSteadyBattery(t *testing.T) {
	cases := []struct{ prev, mv, want int }{
		{0, 4054, 4054},    // nothing shown yet
		{4054, 4050, 4050}, // drain is shown
		{4054, 4062, 4054}, // noise up is ignored
		{4054, 4120, 4120}, // charged
	}
	for _, c := range cases {
		if got := steadyBattery(c.prev, c.mv); got != c.want {
			t.Errorf("steadyBattery(%d, %d) = %d, want %d", c.prev, c.mv, got, c.want)
		}
	}
}

func TestFullDue(t *testing.T) {
	cases := []struct {
		sinceFull uint16
		every     int
		want      bool
	}{
		{0, 1, true}, // every frame
		{0, 2, false},
		{1, 2, true},
		{10, 12, false},
		{11, 12, true},
		{40, 12, true}, // the number was lowered
	}
	for _, c := range cases {
		if got := fullDue(c.sinceFull, c.every); got != c.want {
			t.Errorf("fullDue(%d, %d) = %v, want %v", c.sinceFull, c.every, got, c.want)
		}
	}
}
