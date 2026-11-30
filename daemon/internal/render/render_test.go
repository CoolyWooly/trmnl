package render

import (
	"image/png"
	"os"
	"testing"
	"time"

	"trmnl/internal/calendar"
	"trmnl/internal/ccost"
	"trmnl/internal/epd"
	"trmnl/internal/weather"
)

// TestRenderSample renders fixed data. Set RENDER_OUT=/path/file.png to look at it.
func TestRenderSample(t *testing.T) {
	loc := time.FixedZone("ALMT", 5*3600)
	now := time.Date(2026, 11, 30, 14, 20, 0, 0, loc)
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, 30+d, h, m, 0, 0, loc) }

	wx := &weather.Forecast{Current: weather.Current{Temp: -12.4, FeelsLike: -18.2, Humidity: 81, Wind: 4.6, Code: 71, IsDay: true}}
	codes := []int{3, 71, 2, 0, 1, 45, 61, 95}
	for i := 0; i < 24; i++ {
		ts := at(0, 15, 0).Add(time.Duration(i) * time.Hour)
		wx.Hourly = append(wx.Hourly, weather.Hour{Time: ts, Temp: -12 - float64(i%7), Code: codes[i%len(codes)], IsDay: ts.Hour() > 8 && ts.Hour() < 17})
	}
	wx.Daily = []weather.Day{{Date: at(0, 0, 0), Max: -9, Min: -16, Code: 71}, {Date: at(1, 0, 0), Max: -5, Min: -13, Code: 3}}

	cc := &ccost.Summary{Today: 4.12, Week: 31.5, Month: 120.3}
	for i := range cc.Daily {
		cc.Daily[i] = float64((i*7)%11) + 1
	}

	d := Data{
		Now: now, City: "Астана", Weather: wx, CalendarEnabled: true, ClaudeEnabled: true, Claude: cc, BatteryMV: 3920,
		Events: []calendar.Event{
			{Title: "Отпуск Айгерим", Start: at(0, 0, 0), End: at(1, 0, 0), AllDay: true},
			{Title: "Стендап", Start: at(0, 10, 0), End: at(0, 10, 15)},
			{Title: "Ревью архитектуры платёжного сервиса с командой", Start: at(0, 14, 0), End: at(0, 15, 0)},
			{Title: "Звонок с банком", Start: at(0, 16, 30), End: at(0, 17, 0)},
			{Title: "Спортзал", Start: at(0, 19, 0), End: at(0, 20, 30)},
			{Title: "Стендап", Start: at(1, 10, 0), End: at(1, 10, 15)},
			{Title: "Обед с Даниром", Start: at(1, 13, 0), End: at(1, 14, 0)},
		},
	}
	img, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("RENDER_OUT"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, epd.Threshold(img, 140)); err != nil {
			t.Fatal(err)
		}
	}
}
