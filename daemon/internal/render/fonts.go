package render

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// System fonts with Cyrillic, tried in order. Each entry: collection file and
// full names of the regular / bold faces inside it.
var fontCandidates = []struct {
	path          string
	regular, bold string
}{
	{"/System/Library/Fonts/Avenir Next.ttc", "Avenir Next Medium", "Avenir Next Bold"},
	{"/System/Library/Fonts/HelveticaNeue.ttc", "Helvetica Neue Medium", "Helvetica Neue Bold"},
	{"/System/Library/Fonts/Helvetica.ttc", "Helvetica", "Helvetica Bold"},
}

type fontSet struct {
	regular, bold *sfnt.Font
	mu            sync.Mutex
	cache         map[string]font.Face
}

var (
	fontsOnce sync.Once
	fonts     *fontSet
	fontsErr  error
)

func loadFonts() (*fontSet, error) {
	fontsOnce.Do(func() {
		var errs []string
		for _, c := range fontCandidates {
			fs, err := loadCollection(c.path, c.regular, c.bold)
			if err == nil {
				fonts = fs
				return
			}
			errs = append(errs, err.Error())
		}
		fontsErr = fmt.Errorf("no usable font: %s", strings.Join(errs, "; "))
	})
	return fonts, fontsErr
}

func loadCollection(path, regular, bold string) (*fontSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	coll, err := opentype.ParseCollection(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	fs := &fontSet{cache: map[string]font.Face{}}
	var buf sfnt.Buffer
	for i := 0; i < coll.NumFonts(); i++ {
		f, err := coll.Font(i)
		if err != nil {
			continue
		}
		name, _ := f.Name(&buf, sfnt.NameIDFull)
		switch name {
		case regular:
			fs.regular = f
		case bold:
			fs.bold = f
		}
	}
	if fs.regular == nil || fs.bold == nil {
		return nil, fmt.Errorf("%s: faces %q/%q not found", path, regular, bold)
	}
	if gi, _ := fs.regular.GlyphIndex(&buf, 'Ж'); gi == 0 {
		return nil, fmt.Errorf("%s: no Cyrillic", path)
	}
	return fs, nil
}

// face returns a cached face; size is in pixels.
func (fs *fontSet) face(bold bool, size float64) font.Face {
	key := fmt.Sprintf("%v/%.1f", bold, size)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if f, ok := fs.cache[key]; ok {
		return f
	}
	src := fs.regular
	if bold {
		src = fs.bold
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err) // only fails on invalid options
	}
	fs.cache[key] = f
	return f
}
