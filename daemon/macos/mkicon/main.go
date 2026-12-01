// mkicon draws the 1024x1024 app icon: a dark device with an e-ink screen
// showing a sun, a temperature bar and a month grid.
//
//	go run ./macos/mkicon out.png
package main

import (
	"image/color"
	"log"
	"math"
	"os"

	"github.com/fogleman/gg"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: mkicon out.png")
	}
	const S = 1024.0
	dc := gg.NewContext(S, S)

	// Body (macOS icon grid: 824px rounded square, centred).
	dc.DrawRoundedRectangle(100, 100, 824, 824, 186)
	grad := gg.NewLinearGradient(0, 100, 0, 924)
	grad.AddColorStop(0, rgb(0x3a3b3f))
	grad.AddColorStop(1, rgb(0x1f2023))
	dc.SetFillStyle(grad)
	dc.Fill()

	// Screen.
	const sx, sy, sw, sh = 170.0, 250.0, 684.0, 524.0
	dc.DrawRoundedRectangle(sx, sy, sw, sh, 22)
	dc.SetHexColor("#ecebe4")
	dc.Fill()

	ink := "#1b1b1b"
	dc.SetHexColor(ink)
	// Header bar.
	dc.DrawRoundedRectangle(sx+46, sy+44, 300, 34, 17)
	dc.Fill()
	dc.SetLineWidth(8)
	dc.DrawLine(sx+30, sy+112, sx+sw-30, sy+112)
	dc.Stroke()
	dc.DrawLine(sx+sw/2, sy+140, sx+sw/2, sy+sh-40)
	dc.Stroke()

	// Sun.
	cx, cy, r := sx+150.0, sy+250.0, 58.0
	dc.SetLineWidth(14)
	dc.DrawCircle(cx, cy, r)
	dc.Stroke()
	dc.SetLineCap(gg.LineCapRound)
	for i := 0; i < 8; i++ {
		a := float64(i) * math.Pi / 4
		dc.DrawLine(cx+math.Cos(a)*(r+26), cy+math.Sin(a)*(r+26), cx+math.Cos(a)*(r+58), cy+math.Sin(a)*(r+58))
	}
	dc.Stroke()
	// Forecast bars.
	for i := 0; i < 4; i++ {
		x := sx + 54 + float64(i)*64
		h := []float64{70, 110, 90, 130}[i]
		dc.DrawRoundedRectangle(x, sy+sh-60-h, 34, h, 8)
		dc.Fill()
	}

	// Month grid, today highlighted.
	gx, gy, cell := sx+sw/2+40, sy+150.0, 52.0
	for row := 0; row < 5; row++ {
		for col := 0; col < 5; col++ {
			x, y := gx+float64(col)*cell, gy+float64(row)*cell
			if row == 3 && col == 2 {
				dc.DrawRoundedRectangle(x-6, y-6, 40, 40, 8)
				dc.Fill()
				continue
			}
			dc.DrawCircle(x+14, y+14, 9)
			dc.Fill()
		}
	}

	if err := dc.SavePNG(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func rgb(v uint32) color.RGBA {
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}
