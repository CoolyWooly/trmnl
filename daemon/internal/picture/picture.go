// Package picture gets a random anime portrait from Wallhaven (no API key
// needed) and prepares it for the 1-bit panel.
package picture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
)

const (
	searchURL = "https://wallhaven.cc/api/v1/search"
	imageHost = "https://w.wallhaven.cc/"

	// Portraits only. Wallhaven's "SFW" still includes suggestive poses, hence the exclusions.
	query = `+"anime girls" +face -"anime boys" -horror -blood -gore -cleavage -bikini -swimwear -underwear -panties -lingerie -ass -"big boobs" -thighs -"bare shoulders" -lying`

	topPages = 40 // of 24 results, by favorites: about 960 of 3200 pictures (December 2026)

	maxBytes  = 5 << 20
	maxPixels = 40_000_000
)

// Fetch returns a random popular picture cropped to w×h and dithered to black and white.
func Fetch(ctx context.Context, w, h int) (image.Image, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	q := url.Values{}
	q.Set("q", query)
	q.Set("categories", "010") // anime
	q.Set("purity", "100")     // SFW
	q.Set("ratios", "4x3,5x4,16x10,16x9,1x1")
	q.Set("sorting", "favorites")
	q.Set("page", strconv.Itoa(1+rand.IntN(topPages)))
	body, err := get(ctx, searchURL+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	paths, err := candidates(body)
	if err != nil {
		return nil, err
	}
	path := paths[rand.IntN(len(paths))]
	body, err = get(ctx, path)
	if err != nil {
		return nil, err
	}
	src, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return dither(src, w, h), nil
}

func get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wallhaven: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err == nil && len(b) > maxBytes {
		err = errors.New("wallhaven: response too large")
	}
	return b, err
}

// candidates returns the URLs of the search results that are safe to
// download, at least one.
func candidates(body []byte) ([]string, error) {
	var r struct {
		Data []struct {
			Path     string `json:"path"`
			Purity   string `json:"purity"`
			FileSize int    `json:"file_size"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("wallhaven: %w", err)
	}
	var paths []string
	for _, p := range r.Data {
		if p.Purity == "sfw" && p.FileSize <= maxBytes && strings.HasPrefix(p.Path, imageHost) {
			paths = append(paths, p.Path)
		}
	}
	if len(paths) == 0 {
		return nil, errors.New("wallhaven: no suitable picture")
	}
	return paths, nil
}

func decode(b []byte) (image.Image, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if c.Width < 1 || c.Height < 1 || c.Width > 3*c.Height || c.Height > 3*c.Width || c.Width > maxPixels/c.Height {
		return nil, fmt.Errorf("unsupported size %d×%d", c.Width, c.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// dither crops src to w×h, stretches the contrast and converts it to black
// and white dots.
func dither(src image.Image, w, h int) *image.Paletted {
	full := image.NewGray(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(full, full.Rect, image.White, image.Point{}, draw.Src) // under transparent PNGs
	draw.Draw(full, full.Rect, src, src.Bounds().Min, draw.Over)
	area := trim(full)

	// Scale to cover the frame, then cut the extra width or height.
	sw, sh := w, area.Dy()*w/area.Dx()
	if sh < h {
		sw, sh = area.Dx()*h/area.Dy(), h
	}
	scaled := image.NewGray(image.Rect(0, 0, sw, sh))
	xdraw.CatmullRom.Scale(scaled, scaled.Rect, full, area, xdraw.Src, nil)
	r := image.Rect(0, 0, w, h)
	g := image.NewGray(r)
	draw.Draw(g, r, scaled, busiest(scaled, w, h), draw.Src)

	// The darkest and lightest 3% go solid: more contrast, no stray dots on faces.
	var hist [256]int
	for _, v := range g.Pix {
		hist[v]++
	}
	cut := len(g.Pix) * 3 / 100
	lo, hi := 0, 255
	for n := hist[lo]; n < cut; n += hist[lo] {
		lo++
	}
	for n := hist[hi]; n < cut; n += hist[hi] {
		hi--
	}
	if hi > lo {
		for i, v := range g.Pix {
			g.Pix[i] = uint8(max(0, min(255, (int(v)-lo)*255/(hi-lo))))
		}
	}

	p := image.NewPaletted(r, color.Palette{color.Black, color.White})
	draw.FloydSteinberg.Draw(p, r, g, image.Point{})
	return p
}

// trim returns the image area without solid bars around it (letterboxing).
func trim(g *image.Gray) image.Rectangle {
	solid := func(r image.Rectangle) bool {
		lo, hi := uint8(255), uint8(0)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				v := g.GrayAt(x, y).Y
				lo, hi = min(lo, v), max(hi, v)
			}
		}
		return hi <= lo || hi-lo < 24 // JPEG noise
	}
	r := g.Rect
	for r.Dy() > 1 && solid(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1)) {
		r.Min.Y++
	}
	for r.Dy() > 1 && solid(image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y)) {
		r.Max.Y--
	}
	for r.Dx() > 1 && solid(image.Rect(r.Min.X, r.Min.Y, r.Min.X+1, r.Max.Y)) {
		r.Min.X++
	}
	for r.Dx() > 1 && solid(image.Rect(r.Max.X-1, r.Min.Y, r.Max.X, r.Max.Y)) {
		r.Max.X--
	}
	if r.Dx() < g.Rect.Dx()/2 || r.Dy() < g.Rect.Dy()/2 {
		return g.Rect // a small drawing on an empty page, not bars
	}
	return r
}

// busiest returns the corner of the w×h window with the most detail, which is
// where the character is. g already has the window's width or height.
func busiest(g *image.Gray, w, h int) image.Point {
	cols, rows := make([]int, g.Rect.Dx()), make([]int, g.Rect.Dy())
	for y := 1; y < g.Rect.Dy(); y++ {
		for x := 1; x < g.Rect.Dx(); x++ {
			v := int(g.GrayAt(x, y).Y)
			dx, dy := v-int(g.GrayAt(x-1, y).Y), v-int(g.GrayAt(x, y-1).Y)
			e := max(dx, -dx) + max(dy, -dy)
			cols[x] += e
			rows[y] += e
		}
	}
	return image.Pt(maxWindow(cols, w), maxWindow(rows, h))
}

// maxWindow returns the start of the n-long window of a with the largest sum,
// the middle one if nothing beats it.
func maxWindow(a []int, n int) int {
	sum := make([]int, len(a)+1)
	for i, v := range a {
		sum[i+1] = sum[i] + v
	}
	best := (len(a) - n) / 2
	for i := 0; i+n <= len(a); i++ {
		if sum[i+n]-sum[i] > sum[best+n]-sum[best] {
			best = i
		}
	}
	return best
}
