package render

import (
	"math"

	"github.com/fogleman/gg"

	"trmnl/internal/weather"
)

// drawIcon draws a weather icon inside the square (x, y, s, s).
func drawIcon(dc *gg.Context, kind weather.Icon, isDay bool, x, y, s float64) {
	lw := math.Max(2, s/18)
	dc.Push()
	defer dc.Pop()
	dc.SetLineWidth(lw)
	dc.SetLineCap(gg.LineCapRound)
	dc.SetLineJoin(gg.LineJoinRound)

	switch kind {
	case weather.IconClear:
		if isDay {
			sun(dc, x+s/2, y+s/2, s*0.22, s*0.40, lw)
		} else {
			moon(dc, x+s/2, y+s/2, s*0.32)
		}
	case weather.IconPartly:
		if isDay {
			sun(dc, x+s*0.36, y+s*0.34, s*0.15, s*0.29, lw)
		} else {
			moon(dc, x+s*0.38, y+s*0.34, s*0.22)
		}
		cloud(dc, x+s*0.22, y+s*0.40, s*0.72, s*0.42, lw)
	case weather.IconCloudy:
		cloud(dc, x+s*0.08, y+s*0.22, s*0.84, s*0.50, lw)
	case weather.IconFog:
		for i, w := range []float64{0.70, 0.84, 0.62, 0.78} {
			yy := y + s*(0.28+0.15*float64(i))
			x0 := x + s*(1-w)/2
			dc.DrawLine(x0, yy, x0+s*w, yy)
			dc.Stroke()
		}
	case weather.IconDrizzle, weather.IconRain, weather.IconSleet, weather.IconSnow, weather.IconThunder:
		cloud(dc, x+s*0.08, y+s*0.10, s*0.84, s*0.48, lw)
		base := y + s*0.66
		switch kind {
		case weather.IconDrizzle:
			for i := 0; i < 3; i++ {
				cx := x + s*(0.32+0.18*float64(i))
				dc.DrawCircle(cx, base+s*0.08, lw*0.9)
				dc.DrawCircle(cx-s*0.05, base+s*0.22, lw*0.9)
			}
			dc.Fill()
		case weather.IconRain:
			for i := 0; i < 3; i++ {
				cx := x + s*(0.34+0.18*float64(i))
				dc.DrawLine(cx, base, cx-s*0.08, base+s*0.26)
			}
			dc.Stroke()
		case weather.IconSleet:
			cx := x + s*0.36
			dc.DrawLine(cx, base, cx-s*0.08, base+s*0.26)
			dc.Stroke()
			flake(dc, x+s*0.62, base+s*0.13, s*0.10)
		case weather.IconSnow:
			for i := 0; i < 3; i++ {
				cx := x + s*(0.30+0.20*float64(i))
				cy := base + s*0.09 + s*0.10*float64(i%2)
				flake(dc, cx, cy, s*0.085)
			}
		case weather.IconThunder:
			dc.MoveTo(x+s*0.54, base-s*0.04)
			dc.LineTo(x+s*0.40, base+s*0.17)
			dc.LineTo(x+s*0.51, base+s*0.17)
			dc.LineTo(x+s*0.44, base+s*0.33)
			dc.LineTo(x+s*0.64, base+s*0.10)
			dc.LineTo(x+s*0.53, base+s*0.10)
			dc.ClosePath()
			dc.Fill()
		}
	}
}

func sun(dc *gg.Context, cx, cy, r, rayR, lw float64) {
	dc.DrawCircle(cx, cy, r)
	dc.Stroke()
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		r0 := r + lw*1.8
		dc.DrawLine(cx+math.Cos(a)*r0, cy+math.Sin(a)*r0, cx+math.Cos(a)*rayR, cy+math.Sin(a)*rayR)
	}
	dc.Stroke()
}

func moon(dc *gg.Context, cx, cy, r float64) {
	dc.SetRGB(0, 0, 0)
	dc.DrawCircle(cx, cy, r)
	dc.Fill()
	dc.SetRGB(1, 1, 1)
	dc.DrawCircle(cx+r*0.45, cy-r*0.30, r*0.82)
	dc.Fill()
	dc.SetRGB(0, 0, 0)
}

// cloud draws an outlined cloud with a white fill (so it can cover a sun).
func cloud(dc *gg.Context, x, y, w, h, lw float64) {
	// Union of a flat-bottomed pill and three bumps; drawn black, then white
	// inset by the line width, which leaves a clean outline.
	shape := func(inset float64) {
		ph := h * 0.45
		dc.DrawRoundedRectangle(x+w*0.06+inset, y+h-ph+inset, w*0.88-2*inset, ph-2*inset, ph/2-inset)
		dc.DrawCircle(x+w*0.32, y+h*0.56, h*0.30-inset)
		dc.DrawCircle(x+w*0.55, y+h*0.42, h*0.42-inset)
		dc.DrawCircle(x+w*0.75, y+h*0.62, h*0.26-inset)
		dc.Fill()
	}
	dc.SetRGB(0, 0, 0)
	shape(0)
	dc.SetRGB(1, 1, 1)
	shape(lw)
	// The inset circles leave slivers where they meet; the area between the
	// bump centres is always interior, so paint it white too.
	dc.DrawRectangle(x+w*0.32, y+h*0.42, w*0.43, h*0.58-lw)
	dc.Fill()
	dc.SetRGB(0, 0, 0)
}

func flake(dc *gg.Context, cx, cy, r float64) {
	for i := 0; i < 3; i++ {
		a := float64(i)*math.Pi/3 + math.Pi/2
		dc.DrawLine(cx-math.Cos(a)*r, cy-math.Sin(a)*r, cx+math.Cos(a)*r, cy+math.Sin(a)*r)
	}
	dc.Stroke()
}
