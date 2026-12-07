package app

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed default_config.toml
var defaultConfig []byte

// Config is stored as TOML and sent to the macOS app as JSON.
type Config struct {
	IntervalMinutes int `toml:"interval_minutes" json:"interval_minutes"`

	Weather struct {
		City      string  `toml:"city" json:"city"`
		Latitude  float64 `toml:"latitude" json:"latitude"`
		Longitude float64 `toml:"longitude" json:"longitude"`
	} `toml:"weather" json:"weather"`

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

	// Jira Cloud issues; the API token is in the Keychain (see internal/jira).
	Jira struct {
		Enabled bool   `toml:"enabled" json:"enabled"`
		URL     string `toml:"url" json:"url"`
		Email   string `toml:"email" json:"email"`
		JQL     string `toml:"jql" json:"jql"`
	} `toml:"jira" json:"jira"`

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
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, err
	}
	c.normalize()
	return &c, nil
}

func (c *Config) normalize() {
	if c.IntervalMinutes <= 0 {
		c.IntervalMinutes = 5
	}
	if c.IntervalMinutes > 180 {
		c.IntervalMinutes = 180
	}
	if c.Calendar.Exclude == nil {
		c.Calendar.Exclude = []string{}
	}
	if c.Jira.JQL == "" {
		c.Jira.JQL = "assignee = currentUser() AND statusCategory != Done ORDER BY priority DESC, updated DESC"
	}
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
