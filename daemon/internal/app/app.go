// Package app keeps the dashboard data fresh and renders frames.
package app

import (
	"context"
	"errors"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"trmnl/internal/calendar"
	"trmnl/internal/ccost"
	"trmnl/internal/climits"
	"trmnl/internal/epd"
	"trmnl/internal/jira"
	"trmnl/internal/render"
	"trmnl/internal/weather"
)

const (
	weatherTTL  = 15 * time.Minute
	calendarTTL = 4 * time.Minute
	claudeTTL   = 4 * time.Minute
	limitsTTL   = 4 * time.Minute
	jiraTTL     = 4 * time.Minute
)

// Source is the state of one data source, shown in the macOS app.
type Source struct {
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	At      time.Time `json:"at"` // last successful fetch
}

type App struct {
	loc *time.Location

	mu         sync.Mutex
	cfg        *Config
	wx         *weather.Forecast
	wxErr      string
	wxAt       time.Time
	wxOK       time.Time
	events     []calendar.Event
	calErr     string
	calAt      time.Time
	calOK      time.Time
	claude     *ccost.Summary
	claudeAt   time.Time
	limits     *climits.Limits
	limitsErr  string
	limitsAt   time.Time
	issues     []jira.Issue
	jiraErr    string
	jiraAt     time.Time
	jiraOK     time.Time
	lastBattMV int
}

func New(cfg *Config) *App { return &App{cfg: cfg, loc: time.Local} }

func (a *App) Config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return *a.cfg
}

// SetConfig swaps the config and makes every source refetch.
func (a *App) SetConfig(c *Config) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c.Weather.Latitude != a.cfg.Weather.Latitude || c.Weather.Longitude != a.cfg.Weather.Longitude {
		a.wx = nil
	}
	a.cfg = c
	a.invalidateLocked()
}

// Invalidate makes the next Refresh refetch everything.
func (a *App) Invalidate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.invalidateLocked()
}

func (a *App) invalidateLocked() {
	a.wxAt, a.calAt, a.claudeAt, a.limitsAt, a.jiraAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}
}

// Refresh re-fetches whatever is stale. Failures keep the last good data.
func (a *App) Refresh(ctx context.Context) {
	now := time.Now()
	a.mu.Lock()
	cfg := *a.cfg
	needWx := now.Sub(a.wxAt) > weatherTTL
	needCal := cfg.Calendar.Enabled && now.Sub(a.calAt) > calendarTTL
	needClaude := cfg.Claude.Enabled && now.Sub(a.claudeAt) > claudeTTL
	needLimits := cfg.Claude.Limits && now.Sub(a.limitsAt) > limitsTTL
	needJira := cfg.Jira.Enabled && now.Sub(a.jiraAt) > jiraTTL
	a.mu.Unlock()

	var wg sync.WaitGroup
	if needWx {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := weather.Fetch(ctx, cfg.Weather.Latitude, cfg.Weather.Longitude, a.loc)
			a.mu.Lock()
			defer a.mu.Unlock()
			if err != nil {
				log.Printf("weather: %v", err)
				a.wxErr = "нет связи с Open-Meteo"
				a.wxAt = now.Add(-weatherTTL + time.Minute) // retry in a minute
				return
			}
			a.wx, a.wxErr, a.wxAt, a.wxOK = f, "", now, now
		}()
	}
	if needCal {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The whole month (for the grid) plus a week ahead (for "next event").
			from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, a.loc)
			to := from.AddDate(0, 1, 0)
			if week := time.Date(now.Year(), now.Month(), now.Day()+8, 0, 0, 0, 0, a.loc); week.After(to) {
				to = week
			}
			evs, err := calendar.Fetch(ctx, cfg.HelperPath(), from, to, cfg.Calendar.Exclude)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.calAt = now
			if err != nil {
				log.Printf("calendar: %v", err)
				if errors.Is(err, calendar.ErrNoAccess) {
					a.calErr = "Нет доступа: Настройки → Конфиденциальность → Календари"
				} else {
					a.calErr = "Календарь недоступен"
				}
				return
			}
			a.events, a.calErr, a.calOK = evs, "", now
		}()
	}
	if needClaude {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := ccost.Compute(cfg.ProjectsPath(), now)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.claudeAt = now
			if err != nil {
				log.Printf("claude cost: %v", err)
				return
			}
			a.claude = s
		}()
	}
	if needLimits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := climits.Fetch(ctx)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.limitsAt = now
			if err != nil {
				log.Printf("claude limits: %v", err)
				switch {
				case errors.Is(err, climits.ErrTokenExpired):
					a.limitsErr = "токен истёк: запустите claude"
				case errors.Is(err, climits.ErrNoToken):
					a.limitsErr = "нет входа в Claude Code"
				default:
					a.limitsErr = "лимиты недоступны"
				}
				return
			}
			a.limits, a.limitsErr = l, ""
		}()
	}
	if needJira {
		wg.Add(1)
		go func() {
			defer wg.Done()
			is, err := jira.Fetch(ctx, cfg.Jira.URL, cfg.Jira.Email, cfg.Jira.JQL)
			a.mu.Lock()
			defer a.mu.Unlock()
			a.jiraAt = now
			if err != nil {
				log.Printf("jira: %v", err)
				if errors.Is(err, jira.ErrNoToken) || errors.Is(err, jira.ErrAuth) {
					a.jiraErr = err.Error()
				} else {
					a.jiraErr = "Jira недоступна"
				}
				return
			}
			a.issues, a.jiraErr, a.jiraOK = is, "", now
		}()
	}
	wg.Wait()
}

// Sources reports the state of each data source.
func (a *App) Sources() []Source {
	a.mu.Lock()
	defer a.mu.Unlock()
	src := []Source{
		{Name: "Погода", Enabled: true, OK: a.wx != nil && a.wxErr == "", Error: a.wxErr, At: a.wxOK},
		{Name: "Календарь", Enabled: a.cfg.Calendar.Enabled, OK: a.calErr == "" && !a.calOK.IsZero(), Error: a.calErr, At: a.calOK},
	}
	cost := Source{Name: "Расходы Claude Code", Enabled: a.cfg.Claude.Enabled}
	if a.claude != nil {
		cost.OK, cost.At = true, a.claude.Computed
	}
	lim := Source{Name: "Лимиты Claude", Enabled: a.cfg.Claude.Limits, Error: a.limitsErr}
	if a.limits != nil {
		lim.OK, lim.At = a.limitsErr == "", a.limits.Fetched
	}
	jr := Source{Name: "Jira", Enabled: a.cfg.Jira.Enabled, OK: a.jiraErr == "" && !a.jiraOK.IsZero(), Error: a.jiraErr, At: a.jiraOK}
	return append(src, cost, lim, jr)
}

// Frame renders the dashboard and returns the panel bitmap plus the 1-bit image.
func (a *App) Frame(batteryMV int) ([]byte, *image.Gray, error) {
	a.mu.Lock()
	if batteryMV > 0 {
		a.lastBattMV = batteryMV
	}
	d := render.Data{
		Now:             time.Now(),
		City:            a.cfg.Weather.City,
		Weather:         a.wx,
		WeatherErr:      a.wxErr,
		CalendarEnabled: a.cfg.Calendar.Enabled,
		Events:          a.events,
		CalendarErr:     a.calErr,
		ClaudeEnabled:   a.cfg.Claude.Enabled,
		Claude:          a.claude,
		LimitsEnabled:   a.cfg.Claude.Limits,
		Limits:          a.limits,
		LimitsErr:       a.limitsErr,
		JiraEnabled:     a.cfg.Jira.Enabled,
		Jira:            a.issues,
		JiraErr:         a.jiraErr,
		BatteryMV:       a.lastBattMV,
	}
	a.mu.Unlock()

	img, err := render.Render(d)
	if err != nil {
		return nil, nil, err
	}
	bw := epd.Threshold(img, 140)
	return epd.Pack(bw), bw, nil
}

// SleepSeconds aligns the next wake to the interval grid (…:00, :05, :10 …).
func (a *App) SleepSeconds(now time.Time) uint16 {
	iv := time.Duration(a.Config().IntervalMinutes) * time.Minute
	next := now.Truncate(iv).Add(iv)
	d := next.Sub(now)
	if d < iv/3 {
		d += iv
	}
	sec := int(d.Seconds()) + 2 // land just after the boundary
	return uint16(min(sec, 65000))
}

func SavePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	f.Close()
	return os.Rename(tmp, path)
}
