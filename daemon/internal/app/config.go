package app

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed default_config.toml
var defaultConfig []byte

// Config is stored as TOML and sent to the macOS app as JSON.
type Config struct {
	IntervalMinutes   int `toml:"interval_minutes" json:"interval_minutes"`
	FullRefreshFrames int `toml:"full_refresh_frames" json:"full_refresh_frames"` // every Nth frame is a full refresh

	// Quiet is when the screen is not redrawn, in local "HH:MM"; it may span midnight.
	Quiet struct {
		Enabled bool   `toml:"enabled" json:"enabled"`
		From    string `toml:"from" json:"from"`
		To      string `toml:"to" json:"to"`
	} `toml:"quiet" json:"quiet"`

	Calendar struct {
		Enabled bool     `toml:"enabled" json:"enabled"`
		Helper  string   `toml:"helper,omitempty" json:"-"`
		Exclude []string `toml:"exclude" json:"exclude"`
	} `toml:"calendar" json:"calendar"`

	Claude struct {
		Enabled     bool   `toml:"enabled" json:"enabled"`
		ProjectsDir string `toml:"projects_dir,omitempty" json:"-"`
		Limits      bool   `toml:"limits" json:"limits"`
	} `toml:"claude" json:"claude"`

	// The TRMNL this Mac serves; empty = bind the first one that shows up.
	Device struct {
		ID   string `toml:"id" json:"id"`
		Name string `toml:"name" json:"name"`
	} `toml:"device" json:"device"`
}

func StateDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "trmnl")
}

// LoadConfig reads path, creating it from the defaults if it does not exist.
func LoadConfig(path string) (*Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, defaultConfig, 0o644); err != nil {
			return nil, err
		}
	}
	var c Config
	c.Quiet.Enabled = true // configs older than [quiet]: 23:00 to 06:00, see Normalize
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, err
	}
	c.Normalize()
	return &c, nil
}

// Normalize replaces missing and out-of-range values.
func (c *Config) Normalize() {
	if c.IntervalMinutes <= 0 {
		c.IntervalMinutes = 5
	}
	if c.IntervalMinutes > 180 {
		c.IntervalMinutes = 180
	}
	if c.FullRefreshFrames <= 0 {
		c.FullRefreshFrames = 12
	}
	if c.FullRefreshFrames > 1000 {
		c.FullRefreshFrames = 1000
	}
	c.Quiet.From = clock(c.Quiet.From, "23:00")
	c.Quiet.To = clock(c.Quiet.To, "06:00")
	if c.Calendar.Exclude == nil {
		c.Calendar.Exclude = []string{}
	}
}

// clock returns s as zero-padded HH:MM, so times compare as strings, or def if
// s is not a time.
func clock(s, def string) string {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return def
	}
	return t.Format("15:04")
}

// QuietAt tells if the screen must not be redrawn at t. Equal From and To mean never.
func (c *Config) QuietAt(t time.Time) bool {
	q, now := c.Quiet, t.Format("15:04")
	if q.From <= q.To {
		return q.Enabled && q.From <= now && now < q.To
	}
	return q.Enabled && (now >= q.From || now < q.To)
}

// Save writes the config atomically.
func (c *Config) Save(path string) error {
	var buf bytes.Buffer
	buf.WriteString("# TRMNL settings. The TRMNL app edits this file; you can too (restart the app after).\n\n")
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HelperPath is the calhelper binary: configured, or next to this executable.
func (c *Config) HelperPath() string {
	if c.Calendar.Helper != "" {
		return expandHome(c.Calendar.Helper)
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "calhelper")
}

func (c *Config) ProjectsPath() string {
	if c.Claude.ProjectsDir != "" {
		return expandHome(c.Claude.ProjectsDir)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return home + p[1:]
	}
	return p
}
