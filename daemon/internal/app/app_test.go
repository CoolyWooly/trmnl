package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// "Обновить сейчас" and new settings must not ask Claude for the limits again.
func TestInvalidateKeepsLimits(t *testing.T) {
	now := time.Now()
	a := &App{cfg: &Config{}, picAt: now, calAt: now, limitsAt: now}
	a.Invalidate()
	a.SetConfig(&Config{})
	if !a.picAt.IsZero() || !a.calAt.IsZero() {
		t.Error("the picture and the calendar must refetch")
	}
	if !a.limitsAt.Equal(now) {
		t.Error("the limits must not refetch")
	}
}

func TestQuietAt(t *testing.T) {
	cases := []struct {
		on       bool
		from, to string
		at       string
		want     bool
	}{
		{true, "23:00", "06:00", "22:59", false}, // over midnight
		{true, "23:00", "06:00", "23:00", true},
		{true, "23:00", "06:00", "00:00", true},
		{true, "23:00", "06:00", "05:59", true},
		{true, "23:00", "06:00", "06:00", false},
		{true, "13:30", "14:15", "13:29", false}, // within a day
		{true, "13:30", "14:15", "13:30", true},
		{true, "13:30", "14:15", "14:15", false},
		{true, "08:00", "08:00", "08:00", false}, // empty
		{false, "23:00", "06:00", "00:00", false},
	}
	for _, c := range cases {
		var cfg Config
		cfg.Quiet.Enabled, cfg.Quiet.From, cfg.Quiet.To = c.on, c.from, c.to
		at, _ := time.Parse("15:04", c.at)
		if got := cfg.QuietAt(at); got != c.want {
			t.Errorf("%v %s-%s at %s = %v, want %v", c.on, c.from, c.to, c.at, got, c.want)
		}
	}
}

func TestLoadQuiet(t *testing.T) {
	cases := []struct {
		name, toml string
		on         bool
		from, to   string
	}{
		{"older config", "interval_minutes = 1", true, "23:00", "06:00"},
		{"set by hand", "[quiet]\nenabled = true\nfrom = \"9:05\"\nto = \"25:00\"", true, "09:05", "06:00"},
		{"off", "[quiet]\nenabled = false\nfrom = \"01:00\"\nto = \"02:00\"", false, "01:00", "02:00"},
	}
	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte(c.toml), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if q := cfg.Quiet; q.Enabled != c.on || q.From != c.from || q.To != c.to {
			t.Errorf("%s: got %+v", c.name, q)
		}
	}
}
