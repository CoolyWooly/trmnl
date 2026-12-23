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

func TestNightWake(t *testing.T) {
	cases := []struct {
		h, m int
		wake uint8
		want bool
	}{
		{22, 59, 1, false},
		{23, 0, 1, true},
		{0, 0, 1, true},
		{5, 59, 1, true},
		{6, 0, 1, false},
		{2, 0, 2, false}, // button
		{2, 0, 0, false}, // reset: the screen may be blank
	}
	for _, c := range cases {
		now := time.Date(2026, 12, 23, c.h, c.m, 0, 0, time.Local)
		if got := nightWake(now, c.wake); got != c.want {
			t.Errorf("nightWake(%02d:%02d, %d) = %v, want %v", c.h, c.m, c.wake, got, c.want)
		}
	}
}

func TestFullDue(t *testing.T) {
	last := time.Date(2026, 12, 23, 12, 0, 5, 0, time.Local)
	cases := []struct {
		name            string
		after           time.Duration
		interval, every int
		want            bool
	}{
		{"on time", 60 * time.Minute, 5, 60, true},
		{"wake a few seconds early", 60*time.Minute - 4*time.Second, 5, 60, true},
		{"one wake before", 55 * time.Minute, 5, 60, false},
		{"1-minute wakes: one before", 59 * time.Minute, 1, 60, false},
		{"every wake", time.Minute, 1, 1, true},
		{"shorter than the interval", 30 * time.Minute, 30, 10, true},
	}
	for _, c := range cases {
		if got := fullDue(last.Add(c.after), last, c.interval, c.every); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if !fullDue(last, time.Time{}, 5, 1440) {
		t.Error("never refreshed: want due")
	}
}
