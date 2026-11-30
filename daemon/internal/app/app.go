// Package app keeps the dashboard data fresh and serves frames to the device.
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
	"trmnl/internal/epd"
	"trmnl/internal/render"
	"trmnl/internal/weather"
)

const (
	weatherTTL  = 15 * time.Minute
	calendarTTL = 4 * time.Minute
	claudeTTL   = 4 * time.Minute
)

type App struct {
	cfg *Config
	loc *time.Location

	mu         sync.Mutex
	wx         *weather.Forecast
	wxErr      string
	wxAt       time.Time
	events     []calendar.Event
	calErr     string
	calAt      time.Time
	claude     *ccost.Summary
	claudeAt   time.Time
	lastBattMV int
}

func New(cfg *Config) *App { return &App{cfg: cfg, loc: time.Local} }

// Refresh re-fetches whatever is stale. Failures keep the last good data.
func (a *App) Refresh(ctx context.Context) {
	now := time.Now()
	var wg sync.WaitGroup

	if now.Sub(a.wxAt) > weatherTTL {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := weather.Fetch(ctx, a.cfg.Weather.Latitude, a.cfg.Weather.Longitude, a.loc)
			a.mu.Lock()
			defer a.mu.Unlock()
			if err != nil {
				log.Printf("weather: %v", err)
				a.wxErr = err.Error()
				a.wxAt = now.Add(-weatherTTL + time.Minute) // retry in a minute
				return
			}
			a.wx, a.wxErr, a.wxAt = f, "", now
		}()
	}
	if a.cfg.Calendar.Enabled && now.Sub(a.calAt) > calendarTTL {
		wg.Add(1)
		go func() {
			defer wg.Done()
			evs, err := calendar.Fetch(ctx, a.cfg.Calendar.Helper, a.cfg.Calendar.Exclude)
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
			a.events, a.calErr = evs, ""
		}()
	}
	if a.cfg.Claude.Enabled && now.Sub(a.claudeAt) > claudeTTL {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := ccost.Compute(a.cfg.Claude.ProjectsDir, now)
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
	wg.Wait()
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
	iv := time.Duration(a.cfg.IntervalMinutes) * time.Minute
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
