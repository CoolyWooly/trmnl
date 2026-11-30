package app

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed default_config.toml
var defaultConfig []byte

type Config struct {
	IntervalMinutes int `toml:"interval_minutes"`

	Weather struct {
		City      string  `toml:"city"`
		Latitude  float64 `toml:"latitude"`
		Longitude float64 `toml:"longitude"`
	} `toml:"weather"`

	Calendar struct {
		Enabled bool     `toml:"enabled"`
		Helper  string   `toml:"helper"`
		Exclude []string `toml:"exclude"`
	} `toml:"calendar"`

	Claude struct {
		Enabled     bool   `toml:"enabled"`
		ProjectsDir string `toml:"projects_dir"`
		Limits      bool   `toml:"limits"`
	} `toml:"claude"`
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
	if c.IntervalMinutes <= 0 {
		c.IntervalMinutes = 5
	}
	home, _ := os.UserHomeDir()
	if c.Claude.ProjectsDir == "" {
		c.Claude.ProjectsDir = "~/.claude/projects"
	}
	c.Claude.ProjectsDir = strings.Replace(c.Claude.ProjectsDir, "~", home, 1)
	if c.Calendar.Helper == "" {
		exe, _ := os.Executable()
		c.Calendar.Helper = filepath.Join(filepath.Dir(exe), "calhelper")
	}
	return &c, nil
}
