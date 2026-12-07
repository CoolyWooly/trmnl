// Package render draws the 800x480 dashboard.
package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/fogleman/gg"

	"trmnl/internal/calendar"
	"trmnl/internal/ccost"
	"trmnl/internal/climits"
	"trmnl/internal/jira"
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

	LimitsEnabled bool
	Limits        *climits.Limits
	LimitsErr     string

	JiraEnabled bool
	Jira        []jira.Issue
	JiraErr     string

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

func (c *canvas) white() { c.SetRGB(1, 1, 1) }
func (c *canvas) black() { c.SetRGB(0, 0, 0) }

// Render draws the dashboard. The result is grayscale (antialiased); the
// caller thresholds it to 1 bit.
func Render(d Data) (image.Image, error) {
	fs, err := loadFonts()
	if err != nil {
		return nil, err
	}
	c := &canvas{gg.NewContext(W, H), fs}
	c.white()
	c.Clear()
	c.black()

	header(c, d)
	if d.JiraEnabled {
		weatherCompact(c, d)
		jiraBlock(c, d)
	} else {
		weatherBlock(c, d)
	}
	c.SetLineWidth(2)
	c.DrawLine(400, 78, 400, 390)
	c.Stroke()
	if d.CalendarEnabled {
		calendarBlock(c, d)
	}
	footer(c, d)
	return c.Image(), nil
}

func header(c *canvas, d Data) {
	now := d.Now
	c.font(true, 30)
	c.text(fmt.Sprintf("%s, %d %s", weekdays[now.Weekday()], now.Day(), monthsG[now.Month()-1]), 24, 44)

	x := float64(W - 24)
	if d.BatteryMV > 0 {
		pct := BatteryPercent(d.BatteryMV)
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
	drawIcon(c.Context, weather.IconFor(cur.Code), cur.IsDay, 18, 72, 124)

	c.font(true, 96)
	c.text(temp(cur.Temp), 152, 168)

	c.font(true, 25)
	c.text(c.fit(weather.Describe(cur.Code), 360), 24, 226)

	c.font(false, 19)
	c.text(c.fit(fmt.Sprintf("Ощущается %s · ветер %.0f м/с · %d%%", temp(cur.FeelsLike), cur.Wind, cur.Humidity), 360), 24, 254)

	// Today and the next four days.
	today := time.Date(d.Now.Year(), d.Now.Month(), d.Now.Day(), 0, 0, 0, 0, d.Now.Location())
	var days []weather.Day
	for _, day := range f.Daily {
		if !day.Date.Before(today) {
			days = append(days, day)
			if len(days) == 5 {
				break
			}
		}
	}
	for i, day := range days {
		cx := 24 + 36 + float64(i)*72
		label := fmt.Sprintf("%s %d", wdShort[day.Date.Weekday()], day.Date.Day())
		if i == 0 && day.Date.Equal(today) {
			label = "сегодня"
		}
		weekend := day.Date.Weekday() == time.Saturday || day.Date.Weekday() == time.Sunday
		c.font(weekend, 16)
		c.textCenter(label, cx, 290)
		drawIcon(c.Context, weather.IconFor(day.Code), true, cx-23, 296, 46)
		c.font(true, 21)
		c.textCenter(temp(day.Max), cx, 366)
		c.font(false, 17)
		c.textCenter(temp(day.Min), cx, 390)
	}
}

// weatherCompact is the current weather in one strip, leaving room for Jira.
func weatherCompact(c *canvas, d Data) {
	f := d.Weather
	if f == nil {
		c.font(true, 22)
		c.text("Погода недоступна", 24, 116)
		return
	}
	cur := f.Current
	drawIcon(c.Context, weather.IconFor(cur.Code), cur.IsDay, 18, 76, 62)
	c.font(true, 52)
	t := temp(cur.Temp)
	c.text(t, 88, 128)
	x := 88 + c.width(t) + 14
	w := 384 - x
	c.font(true, 18)
	c.text(c.fit(weather.Describe(cur.Code), w), x, 97)
	c.font(false, 15)
	c.text(c.fit("ощущается "+temp(cur.FeelsLike), w), x, 117)
	c.text(c.fit(fmt.Sprintf("ветер %.0f м/с · %d%%", cur.Wind, cur.Humidity), w), x, 136)
}

// jiraBlock lists Jira issues under the compact weather: a filled square
// marks an issue in progress, an empty one an issue still to do.
func jiraBlock(c *canvas, d Data) {
	const x0, x1, top, rowH = 24.0, 384.0, 192.0, 29.0
	c.hline(x0, x1, 154, 1)
	c.font(true, 20)
	c.text("Jira", x0, 180)
	n := len(d.Jira)
	if n > 0 {
		lbl := fmt.Sprint(n)
		if n >= jira.MaxIssues {
			lbl += "+"
		}
		c.font(false, 15)
		c.textRight(lbl, x1, 180)
	}
	if n == 0 {
		msg := "Нет открытых задач"
		if d.JiraErr != "" {
			msg = d.JiraErr
		}
		c.font(false, 16)
		c.text(c.fit(msg, x1-x0), x0, top+20)
		return
	}

	c.font(true, 15)
	keyW := 0.0
	for _, is := range d.Jira {
		keyW = math.Max(keyW, c.width(is.Key))
	}
	sx := x0 + 18 + keyW + 10
	for i, is := range d.Jira {
		base := top + float64(i)*rowH + 20
		if base > 396 {
			break
		}
		c.SetLineWidth(1.5)
		c.DrawRectangle(x0+1, base-11, 10, 10)
		if is.InProgress {
			c.Fill()
		} else {
			c.Stroke()
		}
		c.font(true, 15)
		c.text(is.Key, x0+18, base)
		c.font(false, 17)
		c.text(c.fit(is.Summary, x1-sx), sx, base)
	}
}

// calendarBlock draws the current month as a grid, marks days with events and
// shows the next upcoming event underneath.
func calendarBlock(c *canvas, d Data) {
	const (
		gx   = 418.0 // grid left
		colW = 52.0
		top  = 134.0 // first row top
		bot  = 356.0 // last row bottom
	)
	now := d.Now
	loc := now.Location()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	daysIn := first.AddDate(0, 1, -1).Day()
	lead := (int(first.Weekday()) + 6) % 7 // Monday first
	rows := (lead + daysIn + 6) / 7
	rowH := (bot - top) / float64(rows)

	title := []rune(monthsN[now.Month()-1])
	title[0] = unicode.ToUpper(title[0])
	c.font(true, 21)
	c.text(fmt.Sprintf("%s %d", string(title), now.Year()), gx+6, 98)

	for i, wd := range []string{"пн", "вт", "ср", "чт", "пт", "сб", "вс"} {
		c.font(i >= 5, 15)
		c.textCenter(wd, gx+colW*float64(i)+colW/2, 124)
	}

	// Which days of the month have events.
	busy := make([]bool, daysIn+2)
	for _, e := range d.Events {
		s, en := e.Start.In(loc), e.End.In(loc)
		if !en.After(s) {
			en = s.Add(time.Minute)
		}
		for day := 1; day <= daysIn; day++ {
			ds := first.AddDate(0, 0, day-1)
			if s.Before(ds.AddDate(0, 0, 1)) && en.After(ds) {
				busy[day] = true
			}
		}
	}

	for day := 1; day <= daysIn; day++ {
		cell := lead + day - 1
		col, row := cell%7, cell/7
		cx := gx + colW*float64(col) + colW/2
		cy := top + rowH*float64(row)
		isToday := day == now.Day()
		if isToday {
			c.DrawRoundedRectangle(cx-21, cy+2, 42, rowH-4, 6)
			c.Fill()
			c.white()
		}
		c.font(isToday || col >= 5, 21)
		base := cy + rowH/2 + 5
		c.textCenter(fmt.Sprint(day), cx, base)
		if busy[day] {
			c.DrawCircle(cx, math.Min(base+9, cy+rowH-5), 2.6)
			c.Fill()
		}
		c.black()
	}

	// Next event (or the calendar error).
	const y = 388.0
	if d.CalendarErr != "" && len(d.Events) == 0 {
		c.font(false, 16)
		c.text(c.fit(d.CalendarErr, 776-gx), gx+6, y)
		return
	}
	if e, ok := nextEvent(d.Events, now); ok {
		s := e.Start.In(loc)
		var when string
		switch {
		case !s.After(now):
			when = "сейчас"
		case sameDay(s, now):
			when = s.Format("15:04")
		case sameDay(s, now.AddDate(0, 0, 1)):
			when = "завтра " + s.Format("15:04")
		default:
			when = fmt.Sprintf("%s %d, %s", wdShort[s.Weekday()], s.Day(), s.Format("15:04"))
		}
		c.font(true, 18)
		c.text(when, gx+6, y)
		tx := gx + 6 + c.width(when) + 10
		c.font(false, 18)
		c.text(c.fit(e.Title, 778-tx), tx, y)
	}
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// nextEvent returns the current or next timed event within the coming week.
func nextEvent(evs []calendar.Event, now time.Time) (calendar.Event, bool) {
	var best calendar.Event
	found := false
	for _, e := range evs {
		if e.AllDay || !e.End.After(now) || e.Start.After(now.AddDate(0, 0, 7)) {
			continue
		}
		if !found || e.Start.Before(best.Start) {
			best, found = e, true
		}
	}
	return best, found
}

func footer(c *canvas, d Data) {
	c.hline(0, W, 404, 2)
	c.font(false, 13)
	c.textRight("обновлено "+d.Now.Format("15:04"), W-24, 470)

	if d.LimitsEnabled {
		limitsFooter(c, d)
		return
	}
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
	const bx, by, bh, bw, gap = 598.0, 412.0, 40.0, 10.0, 3.0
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

// limitsFooter shows the 5-hour and weekly Claude limits as bars, plus spend.
func limitsFooter(c *canvas, d Data) {
	c.font(true, 22)
	c.text("Claude", 24, 449)

	var five, week *climits.Window
	if d.Limits != nil {
		five, week = d.Limits.FiveHour, d.Limits.Week
	}
	gauge(c, 128, 236, "5 часов", five, 5*time.Hour, d)
	gauge(c, 392, 236, "Неделя", week, 7*24*time.Hour, d)

	if d.Limits != nil && d.LimitsErr != "" { // showing old numbers
		c.font(false, 13)
		c.textRight("лимиты на "+d.Limits.Fetched.Format("15:04"), W-24, 449)
	}
	if d.ClaudeEnabled && d.Claude != nil {
		c.font(true, 17)
		v := money(d.Claude.Today)
		c.textRight(v, W-24, 428)
		vw := c.width(v)
		c.font(false, 14)
		c.textRight("сегодня", W-24-vw-6, 428)
	}
}

// paceFraction is the share of the window that has passed: where the bar
// would be if the limit were spent evenly.
func paceFraction(resets, now time.Time, span time.Duration) float64 {
	return math.Max(0, math.Min(1, 1-resets.Sub(now).Seconds()/span.Seconds()))
}

func gauge(c *canvas, x, w float64, label string, win *climits.Window, span time.Duration, d Data) {
	c.font(false, 15)
	c.text(label, x, 426)
	c.SetLineWidth(2)
	c.DrawRectangle(x, 433, w, 16)
	c.Stroke()
	if win == nil {
		c.font(false, 13)
		msg := "нет данных"
		if d.LimitsErr != "" {
			msg = d.LimitsErr
		}
		c.text(c.fit(msg, w), x, 469)
		return
	}
	p := math.Max(0, math.Min(100, win.Percent))
	c.font(true, 17)
	c.textRight(fmt.Sprintf("%.0f%%", p), x+w, 426)
	if p > 0 {
		c.DrawRectangle(x+3, 436, math.Max(2, (w-6)*p/100), 10)
		c.Fill()
	}
	if !win.ResetsAt.IsZero() {
		// Even-pace tick: fill past it means spending faster than the window allows.
		// It sticks out of the frame, with a white gap so it shows over the fill too.
		tx := x + 3 + (w-6)*paceFraction(win.ResetsAt, d.Now, span)
		c.white()
		c.DrawRectangle(tx-3, 436, 6, 10)
		c.Fill()
		c.black()
		c.DrawRectangle(tx-1, 429, 2, 25)
		c.Fill()

		r := win.ResetsAt.In(d.Now.Location())
		var when string
		if sameDay(r, d.Now) {
			when = "сброс в " + r.Format("15:04")
		} else {
			when = fmt.Sprintf("сброс %s %d, %s", wdShort[r.Weekday()], r.Day(), r.Format("15:04"))
		}
		c.font(false, 13)
		c.text(when, x, 469)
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
func temp(t float64) string {
	v := int(math.Round(t))
	switch {
	case v > 0:
		return fmt.Sprintf("+%d°", v)
	case v < 0:
		return fmt.Sprintf("−%d°", -v)
	}
	return "0°"
}

func BatteryPercent(mv int) int {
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
