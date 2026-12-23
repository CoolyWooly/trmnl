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
	"trmnl/internal/picture"
	"trmnl/internal/render"
)

const (
	pictureTTL = time.Hour
	maxDataTTL = 4 * time.Minute // calendar, Claude spend and limits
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
	pic        image.Image // black and white, render.PictureW × PictureH
	picErr     string
	picAt      time.Time
	picOK      time.Time
	events     []calendar.Event
	calErr     string
	calAt      time.Time
	calOK      time.Time
	claude     *ccost.Summary
	claudeAt   time.Time
	limits     *climits.Limits
	limitsErr  string
	limitsAt   time.Time
	lastBattMV int
}

func New(cfg *Config) *App {
	a := &App{cfg: cfg, loc: time.Local}
	a.loadPicture()
	return a
}

func picturePath() string { return filepath.Join(StateDir(), "picture.png") }

// loadPicture restores the last picture, so a restart neither changes it nor
// leaves the screen empty while offline.
func (a *App) loadPicture() {
	f, err := os.Open(picturePath())
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	if img, err := png.Decode(f); err == nil {
		a.pic, a.picAt, a.picOK = img, st.ModTime(), st.ModTime()
	}
}

func (a *App) Config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return *a.cfg
}

// SetConfig swaps the config and makes the calendar and the spend refetch: the
// picture and the limits do not depend on the config.
func (a *App) SetConfig(c *Config) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = c
	a.invalidateLocked()
}

// Invalidate makes the next Refresh refetch everything but the limits: Claude
// answers 429 when asked too often, and this runs on every "Обновить сейчас".
func (a *App) Invalidate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.invalidateLocked()
	a.picAt = time.Time{}
}

func (a *App) invalidateLocked() {
	a.calAt, a.claudeAt = time.Time{}, time.Time{}
}

// Refresh re-fetches whatever is stale. Failures keep the last good data.
func (a *App) Refresh(ctx context.Context) {
	now := time.Now()
	a.mu.Lock()
	cfg := *a.cfg
	// A minute less than the interval, so every wake gets new data.
	dataTTL := min(maxDataTTL, time.Duration(cfg.IntervalMinutes-1)*time.Minute)
	needPic := now.Sub(a.picAt) > pictureTTL
	needCal := cfg.Calendar.Enabled && now.Sub(a.calAt) > dataTTL
	needClaude := cfg.Claude.Enabled && now.Sub(a.claudeAt) > dataTTL
	needLimits := cfg.Claude.Limits && now.Sub(a.limitsAt) > maxDataTTL // not every minute: 429
	a.mu.Unlock()

	var wg sync.WaitGroup
	if needPic {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img, err := picture.Fetch(ctx, render.PictureW, render.PictureH)
			a.mu.Lock()
			defer a.mu.Unlock()
			if err != nil {
				log.Printf("picture: %v", err)
				a.picErr = "нет связи с Wallhaven"
				a.picAt = now.Add(-pictureTTL + time.Minute) // retry in a minute
				return
			}
			a.pic, a.picErr, a.picAt, a.picOK = img, "", now, now
			if err := SavePNG(picturePath(), img); err != nil {
				log.Printf("save picture: %v", err)
			}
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
				var rl climits.RateLimited
				switch {
				case errors.As(err, &rl):
					a.limitsAt = now.Add(rl.Wait - maxDataTTL) // due again after Wait, at the next minute tick
					a.limitsErr = "запросы ограничены до " + now.Add(rl.Wait+time.Minute).Format("15:04")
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
	wg.Wait()
}

// Sources reports the state of each data source.
func (a *App) Sources() []Source {
	a.mu.Lock()
	defer a.mu.Unlock()
	src := []Source{
		{Name: "Картинка", Enabled: true, OK: a.pic != nil && a.picErr == "", Error: a.picErr, At: a.picOK},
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
	return append(src, cost, lim)
}

// Frame renders the dashboard and returns the panel bitmap plus the 1-bit image.
func (a *App) Frame(batteryMV int) ([]byte, *image.Gray, error) {
	a.mu.Lock()
	if batteryMV > 0 {
		a.lastBattMV = batteryMV
	}
	d := render.Data{
		Now:             time.Now(),
		Picture:         a.pic,
		PictureErr:      a.picErr,
		CalendarEnabled: a.cfg.Calendar.Enabled,
		Events:          a.events,
		CalendarErr:     a.calErr,
		ClaudeEnabled:   a.cfg.Claude.Enabled,
		Claude:          a.claude,
		LimitsEnabled:   a.cfg.Claude.Limits,
		Limits:          a.limits,
		LimitsErr:       a.limitsErr,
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
