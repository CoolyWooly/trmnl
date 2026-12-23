package render

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"
	"time"

	"trmnl/internal/calendar"
	"trmnl/internal/ccost"
	"trmnl/internal/climits"
	"trmnl/internal/epd"
)

// TestRenderSample renders fixed data in both footer modes and without a picture.
// Set RENDER_OUT=/path/prefix to write prefix-limits.png, prefix-cost.png and prefix-nopic.png.
func TestRenderSample(t *testing.T) {
	loc := time.FixedZone("ALMT", 5*3600)
	now := time.Date(2026, 11, 30, 14, 20, 0, 0, loc)
	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, loc) }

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

	// A one-pixel checkerboard: any scaling or offset on the way to the panel would smear it.
	pic := image.NewPaletted(image.Rect(0, 0, PictureW, PictureH), color.Palette{color.Black, color.White})
	for i := range pic.Pix {
		pic.Pix[i] = uint8((i%PictureW + i/PictureW) % 2)
	}

	for _, mode := range []string{"limits", "cost", "nopic"} {
		d := Data{
			Now: now, Picture: pic, PictureErr: "нет связи с Wallhaven", CalendarEnabled: true, Events: evs,
			ClaudeEnabled: true, Claude: cc, LimitsEnabled: mode != "cost", Limits: lim, BatteryMV: 3920,
		}
		if mode == "nopic" {
			d.Picture = nil
		}
		img, err := Render(d)
		if err != nil {
			t.Fatal(err)
		}
		bw := epd.Threshold(img, 140)
		if d.Picture != nil {
			for _, p := range []image.Point{{0, 1}, {1, 1}, {200, 170}, {PictureW - 2, PictureH - 2}} {
				if got, want := bw.GrayAt(p.X, 63+p.Y).Y, color.GrayModel.Convert(pic.At(p.X, p.Y)).(color.Gray).Y; got != want {
					t.Errorf("%s: picture pixel %v = %d, want %d", mode, p, got, want)
				}
			}
		}
		if out := os.Getenv("RENDER_OUT"); out != "" {
			f, err := os.Create(out + "-" + mode + ".png")
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, bw); err != nil {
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
