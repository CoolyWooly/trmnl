package render

import (
	"image/png"
	"math"
	"os"
	"testing"
	"time"

	"trmnl/internal/calendar"
	"trmnl/internal/ccost"
	"trmnl/internal/climits"
	"trmnl/internal/epd"
	"trmnl/internal/jira"
	"trmnl/internal/weather"
)

// TestRenderSample renders fixed data in both footer modes and with Jira.
// Set RENDER_OUT=/path/prefix to write prefix-limits.png, prefix-cost.png and prefix-jira.png.
func TestRenderSample(t *testing.T) {
	loc := time.FixedZone("ALMT", 5*3600)
	now := time.Date(2026, 11, 30, 14, 20, 0, 0, loc)
	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, loc) }

	wx := &weather.Forecast{Current: weather.Current{Temp: -12.4, FeelsLike: -18.2, Humidity: 81, Wind: 4.6, Code: 71, IsDay: true}}
	codes := []int{71, 3, 2, 0, 61, 95}
	for i := 0; i < 6; i++ {
		wx.Daily = append(wx.Daily, weather.Day{Date: at(30+i, 0, 0), Max: float64(-9 + i*2), Min: float64(-16 + i), Code: codes[i]})
	}

	cc := &ccost.Summary{Today: 4.12, Week: 31.5, Month: 120.3}
	lim := &climits.Limits{
		FiveHour: &climits.Window{Percent: 37, ResetsAt: at(30, 17, 40)},
		Week:     &climits.Window{Percent: 64, ResetsAt: at(30, 0, 0).AddDate(0, 0, 4).Add(9 * time.Hour)},
		Fetched:  now,
	}
	evs := []calendar.Event{
		{Title: "Отпуск", Start: at(3, 0, 0), End: at(8, 0, 0), AllDay: true},
		{Title: "Стендап", Start: at(12, 10, 0), End: at(12, 10, 15)},
		{Title: "Ревью", Start: at(19, 14, 0), End: at(19, 15, 0)},
		{Title: "Звонок с банком по поводу ипотеки и рефинансирования", Start: at(30, 16, 30), End: at(30, 17, 0)},
	}

	issues := []jira.Issue{
		{Key: "LP-142", Summary: "Возврат платежа по ссылке при частичной отмене заказа", InProgress: true},
		{Key: "CS-87", Summary: "Кросс-селл: рекомендации в корзине", InProgress: true},
		{Key: "LP-150", Summary: "Логи вебхуков банка"},
		{Key: "AIG-9", Summary: "Лимиты на ключ в ai-gateway"},
		{Key: "CS-91", Summary: "Убрать старый эндпоинт популярности"},
		{Key: "PUSH-1203", Summary: "Ретраи для APNs при 429"},
		{Key: "LP-151", Summary: "README для сервиса"},
		{Key: "LP-152", Summary: "Не должна поместиться"},
	}

	for _, mode := range []string{"limits", "cost", "jira"} {
		d := Data{
			Now: now, City: "Астана", Weather: wx, CalendarEnabled: true, Events: evs,
			ClaudeEnabled: true, Claude: cc, LimitsEnabled: mode != "cost", Limits: lim, BatteryMV: 3920,
			JiraEnabled: mode == "jira", Jira: issues,
		}
		img, err := Render(d)
		if err != nil {
			t.Fatal(err)
		}
		if out := os.Getenv("RENDER_OUT"); out != "" {
			f, err := os.Create(out + "-" + mode + ".png")
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, epd.Threshold(img, 140)); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

func TestPaceFraction(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		resets time.Time
		want   float64
	}{
		{now.Add(5 * time.Hour), 0},   // window just started
		{now.Add(2 * time.Hour), 0.6}, // 3 of 5 hours passed
		{now, 1},
		{now.Add(-time.Hour), 1},    // stale reset time
		{now.Add(9 * time.Hour), 0}, // clock skew
	} {
		if got := paceFraction(c.resets, now, 5*time.Hour); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("resets %v: got %v, want %v", c.resets, got, c.want)
		}
	}
}
