// Package epd converts images to the panel's 1-bit format and compresses them
// for the BLE transfer. Must match firmware/src/protocol.h.
package epd

import (
	"hash/crc32"
	"image"
	"image/color"
)

const (
	Width  = 800
	Height = 480
	Bytes  = Width / 8 * Height // 48000
)

// Threshold turns any image into a black/white image of the panel size.
// Pixels darker than the cutoff (0-255 luminance) become black.
func Threshold(src image.Image, cutoff uint8) *image.Gray {
	dst := image.NewGray(image.Rect(0, 0, Width, Height))
	b := src.Bounds()
	for y := 0; y < Height; y++ {
		for x := 0; x < Width; x++ {
			v := uint8(255)
			if x < b.Dx() && y < b.Dy() {
				g := color.GrayModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.Gray)
				if g.Y < cutoff {
					v = 0
				}
			}
			dst.Pix[y*dst.Stride+x] = v
		}
	}
	return dst
}

// Pack returns the panel bitmap: rows top-down, MSB = leftmost pixel, 1 = white.
func Pack(img *image.Gray) []byte {
	out := make([]byte, Bytes)
	for y := 0; y < Height; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+Width]
		for x := 0; x < Width; x++ {
			if row[x] >= 128 {
				out[y*(Width/8)+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return out
}

// CRC is the CRC-32 (IEEE) the firmware checks after decoding.
func CRC(bitmap []byte) uint32 { return crc32.ChecksumIEEE(bitmap) }

// PackBits compresses data with the classic Apple PackBits scheme.
func PackBits(src []byte) []byte {
	out := make([]byte, 0, len(src)/4)
	i := 0
	for i < len(src) {
		// Length of the run starting at i.
		run := 1
		for i+run < len(src) && run < 128 && src[i+run] == src[i] {
			run++
		}
		if run >= 3 {
			out = append(out, byte(int8(1-run)), src[i])
			i += run
			continue
		}
		// Literal block: until a run of 3+ begins or 128 bytes.
		start := i
		for i < len(src) && i-start < 128 {
			if i+2 < len(src) && src[i] == src[i+1] && src[i] == src[i+2] {
				break
			}
			i++
		}
		out = append(out, byte(i-start-1))
		out = append(out, src[start:i]...)
	}
	return out
}

// UnpackBits is the inverse of PackBits (used by tests and the preview tool).
func UnpackBits(src []byte) []byte {
	var out []byte
	for i := 0; i < len(src); {
		n := int8(src[i])
		i++
		switch {
		case n >= 0:
			out = append(out, src[i:i+int(n)+1]...)
			i += int(n) + 1
		case n != -128:
			for k := 0; k < 1-int(n); k++ {
				out = append(out, src[i])
			}
			i++
		}
	}
	return out
}
