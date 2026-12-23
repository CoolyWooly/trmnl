package picture

import (
	"image"
	"image/color"
	"image/draw"
	"slices"
	"testing"
)

func TestCandidates(t *testing.T) {
	got, err := candidates([]byte(`{"data":[
		{"path":"https://w.wallhaven.cc/full/a.jpg","purity":"sketchy","file_size":1000},
		{"path":"https://w.wallhaven.cc/full/b.jpg","purity":"sfw","file_size":99000000},
		{"path":"http://127.0.0.1/c.jpg","purity":"sfw","file_size":1000},
		{"path":"https://w.wallhaven.cc/full/d.jpg","purity":"sfw","file_size":1000}]}`))
	if want := []string{"https://w.wallhaven.cc/full/d.jpg"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := candidates([]byte(`{"data":[]}`)); err == nil {
		t.Fatal("an empty result must be an error")
	}
}

func TestDither(t *testing.T) {
	const w, h = 399, 340
	// Wide, tall, tiny and offset sources all fill the frame.
	for _, r := range []image.Rectangle{image.Rect(0, 0, 1600, 900), image.Rect(0, 0, 300, 900), image.Rect(0, 0, 1, 1), image.Rect(50, 70, 850, 670)} {
		src := image.NewGray(r)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				src.SetGray(x, y, color.Gray{Y: uint8(60 + 120*(x-r.Min.X)/r.Dx())})
			}
		}
		p := dither(src, w, h)
		if p.Bounds() != image.Rect(0, 0, w, h) {
			t.Fatalf("%v: bounds %v", r, p.Bounds())
		}
		// The gradient's low contrast is stretched: left edge black, right edge white.
		if r.Dx() > 1 && (p.ColorIndexAt(0, h/2) != 0 || p.ColorIndexAt(w-1, h/2) != 1) {
			t.Errorf("%v: contrast not stretched", r)
		}
	}
}

func TestTrim(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 100, 80)) // black
	checker(g, image.Rect(0, 10, 100, 70))
	if got, want := trim(g), image.Rect(0, 10, 100, 70); got != want {
		t.Errorf("letterbox: got %v, want %v", got, want)
	}
	small := image.NewGray(image.Rect(0, 0, 100, 80))
	checker(small, image.Rect(45, 35, 55, 45))
	if got := trim(small); got != small.Rect {
		t.Errorf("small drawing: got %v, want the whole image", got)
	}
}

func TestBusiest(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 200, 50))
	if got, want := busiest(g, 100, 50), image.Pt(50, 0); got != want {
		t.Errorf("flat image: got %v, want the middle %v", got, want)
	}
	checker(g, image.Rect(140, 0, 200, 50))
	if got := busiest(g, 100, 50); got.X+100 < 200-1 || got.Y != 0 {
		t.Errorf("detail on the right: got %v", got)
	}
}

func checker(g *image.Gray, r image.Rectangle) {
	draw.Draw(g, r, image.Black, image.Point{}, draw.Src)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if (x+y)%2 == 0 {
				g.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
}
