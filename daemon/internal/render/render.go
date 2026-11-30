// Package render draws the 800x480 dashboard.
package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/fogleman/gg"

	"trmnl/internal/calendar"
	"trmnl/internal/ccost"
	"trmnl/internal/weather"
)

const (
	W = 800
	H = 480
)

type Data struct {
	Now  time.Time
	City string

	Weather    *weather.Forecast
	WeatherErr string

	CalendarEnabled bool
	Events          []calendar.Event
	CalendarErr     string

	ClaudeEnabled bool
	Claude        *ccost.Summary

	BatteryMV int // 0 = unknown
}

var (
	weekdays = []string{"Воскресенье", "Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота"}
	wdShort  = []string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}
	monthsG  = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	monthsN  = []string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}
)

type canvas struct {
	*gg.Context
	fs *fontSet
}

func (c *canvas) font(bold bool, size float64) { c.SetFontFace(c.fs.face(bold, size)) }

func (c *canvas) text(s string, x, y float64)      { c.DrawString(s, x, y) }
func (c *canvas) textRight(s string, x, y float64) { c.DrawStringAnchored(s, x, y, 1, 0) }
func (c *canvas) textCenter(s string, x, y float64) {
	c.DrawStringAnchored(s, x, y, 0.5, 0)
}
func (c *canvas) width(s string) float64 { w, _ := c.MeasureString(s); return w }

// fit shortens s with an ellipsis so it fits maxW in the current font.
func (c *canvas) fit(s string, maxW float64) string {
	if c.width(s) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 0 {
		r = r[:len(r)-1]
		t := strings.TrimRight(string(r), " ,.-") + "…"
		if c.width(t) <= maxW {
			return t
		}
	}
	return "…"
}

func (c *canvas) hline(x0, x1, y, lw float64) {
	c.SetLineWidth(lw)
	c.DrawLine(x0, y, x1, y)
	c.Stroke()
}

// Render draws the dashboard. The result is grayscale (antialiased); the
// caller thresholds it to 1 bit.
func Render(d Data) (image.Image, error) {
	fs, err := loadFonts()
	if err != nil {
		return nil, err
	}
	c := &canvas{gg.NewContext(W, H), fs}
	c.SetRGB(1, 1, 1)
	c.Clear()
	c.SetRGB(0, 0, 0)

	header(c, d)
	weatherBlock(c, d)
	c.SetLineWidth(2)
	c.DrawLine(400, 82, 400, 388)
	c.Stroke()
	calendarBlock(c, d)
	footer(c, d)
	return c.Image(), nil
}

func header(c *canvas, d Data) {
	now := d.Now
	c.font(true, 30)
	c.text(fmt.Sprintf("%s, %d %s", weekdays[now.Weekday()], now.Day(), monthsG[now.Month()-1]), 24, 44)

	x := float64(W - 24)
	if d.BatteryMV > 0 {
		pct := batteryPercent(d.BatteryMV)
		bw, bh := 34.0, 17.0
		bx, by := x-bw-3, 30.0-bh/2-1
		c.SetLineWidth(2)
		c.DrawRectangle(bx, by, bw, bh)
		c.Stroke()
		c.DrawRectangle(bx+bw, by+bh*0.3, 3, bh*0.4)
		c.Fill()
		c.DrawRectangle(bx+3, by+3, (bw-6)*float64(pct)/100, bh-6)
		c.Fill()
		c.font(true, 19)
		lbl := fmt.Sprintf("%d%%", pct)
		c.textRight(lbl, bx-8, 37)
		x = bx - 8 - c.width(lbl) - 22
	}
	if d.City != "" {
		c.font(false, 19)
		c.textRight(d.City, x, 37)
	}
	c.hline(0, W, 62, 2)
}

func weatherBlock(c *canvas, d Data) {
	f := d.Weather
	if f == nil {
		c.font(true, 24)
		c.text("Погода недоступна", 24, 130)
		if d.WeatherErr != "" {
			c.font(false, 16)
			c.text(c.fit(d.WeatherErr, 350), 24, 160)
		}
		return
	}
	cur := f.Current
	drawIcon(c.Context, weather.IconFor(cur.Code), cur.IsDay, 18, 74, 124)

	c.font(true, 96)
	c.text(temp(cur.Temp, c), 152, 170)

	c.font(true, 25)
	c.text(c.fit(weather.Describe(cur.Code), 360), 24, 230)

	c.font(false, 19)
	c.text(c.fit(fmt.Sprintf("Ощущается %s · ветер %.0f м/с · %d%%", temp(cur.FeelsLike, c), cur.Wind, cur.Humidity), 360), 24, 258)
	if len(f.Daily) > 1 {
		t := f.Daily[1]
		c.text(c.fit(fmt.Sprintf("Завтра %s…%s, %s", temp(t.Min, c), temp(t.Max, c), strings.ToLower(weather.Describe(t.Code))), 360), 24, 284)
	}

	// Next five 3-hour slots.
	var slots []weather.Hour
	for _, h := range f.Hourly {
		if h.Time.After(d.Now) && h.Time.Hour()%3 == 0 {
			slots = append(slots, h)
			if len(slots) == 5 {
				break
			}
		}
	}
	for i, h := range slots {
		cx := 24 + 36 + float64(i)*72
		c.font(false, 16)
		c.textCenter(h.Time.Format("15:04"), cx, 320)
		drawIcon(c.Context, weather.IconFor(h.Code), h.IsDay, cx-22, 326, 44)
		c.font(true, 20)
		c.textCenter(temp(h.Temp, c), cx, 392)
	}
}

func calendarBlock(c *canvas, d Data) {
	const x0, x1 = 424.0, 776.0
	y := 96.0
	if !d.CalendarEnabled {
		return
	}
	if d.CalendarErr != "" && len(d.Events) == 0 {
		c.font(true, 18)
		c.text("КАЛЕНДАРЬ", x0, y)
		c.font(false, 18)
		c.text(c.fit(d.CalendarErr, x1-x0), x0, y+32)
		return
	}

	now := d.Now
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	tomorrow := today.AddDate(0, 0, 1)
	dayAfter := today.AddDate(0, 0, 2)

	var todayEv, tomorrowEv []calendar.Event
	for _, e := range d.Events {
		s, en := e.Start.In(now.Location()), e.End.In(now.Location())
		switch {
		case s.Before(tomorrow) && en.After(now):
			todayEv = append(todayEv, e)
		case !s.Before(tomorrow) && s.Before(dayAfter):
			tomorrowEv = append(tomorrowEv, e)
		case e.AllDay && s.Before(dayAfter) && en.After(tomorrow):
			tomorrowEv = append(tomorrowEv, e)
		}
	}

	const rowH, headH, bottom = 31.0, 34.0, 392.0
	section := func(title string, evs []calendar.Event, empty string) {
		if y+headH > bottom {
			return
		}
		c.font(true, 17)
		c.text(title, x0, y)
		y += 10
		if len(evs) == 0 {
			c.font(false, 19)
			c.text(empty, x0, y+rowH-8)
			y += rowH + headH - 10
			return
		}
		for i, e := range evs {
			if y+rowH > bottom {
				break
			}
			if y+2*rowH > bottom && i < len(evs)-1 {
				c.font(false, 17)
				c.text(fmt.Sprintf("и ещё %d", len(evs)-i), x0, y+rowH-8)
				y += rowH
				break
			}
			s := e.Start.In(now.Location())
			active := !e.AllDay && !s.After(now) && e.End.After(now)
			if active {
				c.DrawRectangle(x0-8, y+2, x1-x0+16, rowH-2)
				c.Fill()
				c.SetRGB(1, 1, 1)
			}
			var when string
			switch {
			case e.AllDay:
				when = "весь день"
			case s.Before(today):
				when = "до " + e.End.In(now.Location()).Format("15:04")
			default:
				when = s.Format("15:04")
			}
			tx := x0 + 66
			if e.AllDay {
				c.font(false, 15)
				tx = x0 + 82
			} else {
				c.font(true, 19)
			}
			c.text(when, x0, y+rowH-8)
			c.font(false, 19)
			c.text(c.fit(e.Title, x1-tx), tx, y+rowH-8)
			c.SetRGB(0, 0, 0)
			y += rowH
		}
		y += headH - 6
	}
	section("СЕГОДНЯ", todayEv, "Больше событий нет")
	section(fmt.Sprintf("ЗАВТРА · %s, %d %s", wdShort[tomorrow.Weekday()], tomorrow.Day(), monthsG[tomorrow.Month()-1]),
		tomorrowEv, "Событий нет")
}

func footer(c *canvas, d Data) {
	c.hline(0, W, 404, 2)
	c.font(false, 14)
	c.textRight("обновлено "+d.Now.Format("15:04"), W-24, 474)
	if !d.ClaudeEnabled || d.Claude == nil {
		return
	}
	s := d.Claude
	c.font(true, 20)
	c.text("Claude Code", 24, 436)
	c.font(false, 14)
	c.text("по ценам API", 24, 458)

	stats := []struct {
		label string
		v     float64
	}{
		{"сегодня", s.Today},
		{"7 дней", s.Week},
		{monthsN[d.Now.Month()-1], s.Month},
	}
	for i, st := range stats {
		x := 186 + float64(i)*134
		c.font(false, 15)
		c.text(st.label, x, 428)
		c.font(true, 28)
		c.text(money(st.v), x, 462)
	}

	// 14-day bar chart.
	maxV := 0.0
	for _, v := range s.Daily {
		maxV = math.Max(maxV, v)
	}
	const bx, by, bh, bw, gap = 598.0, 416.0, 42.0, 10.0, 3.0
	for i, v := range s.Daily {
		x := bx + float64(i)*(bw+gap)
		h := 1.0
		if maxV > 0 {
			h = math.Max(1, v/maxV*bh)
		}
		c.DrawRectangle(x, by+bh-h, bw, h)
		c.Fill()
	}
}

func money(v float64) string {
	switch {
	case v >= 1000:
		return fmt.Sprintf("$%.1fk", v/1000)
	case v >= 100:
		return fmt.Sprintf("$%.0f", v)
	default:
		return fmt.Sprintf("$%.2f", v)
	}
}

// temp formats a temperature as "+5°", "−12°" or "0°".
func temp(t float64, c *canvas) string {
	v := int(math.Round(t))
	switch {
	case v > 0:
		return fmt.Sprintf("+%d°", v)
	case v < 0:
		return fmt.Sprintf("−%d°", -v)
	}
	return "0°"
}

func batteryPercent(mv int) int {
	pts := [][2]float64{{3300, 0}, {3500, 5}, {3600, 12}, {3650, 20}, {3700, 33}, {3750, 45}, {3800, 57}, {3900, 72}, {4000, 85}, {4100, 95}, {4150, 100}}
	v := float64(mv)
	if v <= pts[0][0] {
		return 0
	}
	for i := 1; i < len(pts); i++ {
		if v <= pts[i][0] {
			a, b := pts[i-1], pts[i]
			p := a[1] + (v-a[0])/(b[0]-a[0])*(b[1]-a[1])
			return int(math.Round(p/5) * 5)
		}
	}
	return 100
}
