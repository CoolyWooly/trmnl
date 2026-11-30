package epd

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestPackBitsRoundTrip(t *testing.T) {
	cases := [][]byte{
		{},
		{1},
		{1, 1},
		{1, 1, 1},
		bytes.Repeat([]byte{0xff}, 300),
		bytes.Repeat([]byte{1, 2}, 200),
		append(bytes.Repeat([]byte{7}, 129), 1, 2, 3, 3, 3, 3),
	}
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 50; n++ {
		b := make([]byte, r.Intn(2000))
		for i := range b {
			if r.Intn(4) == 0 {
				b[i] = byte(r.Intn(256))
			} else {
				b[i] = 0xff
			}
		}
		cases = append(cases, b)
	}
	for i, c := range cases {
		got := UnpackBits(PackBits(c))
		if !bytes.Equal(got, c) {
			t.Fatalf("case %d: round trip mismatch (len %d vs %d)", i, len(got), len(c))
		}
	}
}

func TestPackBitsWhiteScreenIsSmall(t *testing.T) {
	white := bytes.Repeat([]byte{0xff}, Bytes)
	if n := len(PackBits(white)); n > 1000 {
		t.Fatalf("white screen compressed to %d bytes", n)
	}
}
