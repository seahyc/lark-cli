// Package grouppic draws the picture of a private group of three (the owner, the
// bot and one colleague): the two profile pictures interlocked as yin and yang,
// the colleague's in the upper drop and the owner's in the lower one.
package grouppic

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // profile pictures
	_ "image/jpeg" // profile pictures
	"image/png"
	"math"
	"strings"
	"unicode"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Side is the picture's width and height in pixels.
const Side = 640

const (
	radius = Side / 4 // of each drop's round head
	line   = 5        // half the width of the white S between the two
	// A profile picture is drawn this large, its middle lift pixels above or
	// below the picture's, so that the face sits in its drop's head.
	tile = 600
	lift = 140
	// maxSource keeps a huge picture from using up the memory.
	maxSource = 4096
)

// Person is one of the two. Without a Picture (or with one that cannot be read),
// their drop shows their initials.
type Person struct {
	Name    string
	Picture []byte
}

// Compose returns the group picture as a PNG.
func Compose(upper, lower Person) ([]byte, error) {
	var tiles [2]*image.RGBA
	for i, p := range []Person{upper, lower} {
		tiles[i] = image.NewRGBA(image.Rect(0, 0, tile, tile))
		draw.Draw(tiles[i], tiles[i].Bounds(), image.White, image.Point{}, draw.Src)
		if src, err := decode(p.Picture); err == nil {
			photo(tiles[i], src)
		} else if err := initials(tiles[i], p.Name); err != nil {
			return nil, err
		}
	}
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	out := image.NewRGBA(image.Rect(0, 0, Side, Side))
	const n = 3 // samples each way, to smooth the S
	for y := range Side {
		for x := range Side {
			colours := [3]color.RGBA{
				at(tiles[0], x-(Side-tile)/2, y-Side/2+lift+tile/2),
				at(tiles[1], x-(Side-tile)/2, y-Side/2-lift+tile/2),
				white,
			}
			var sum [3]int
			for i := range n * n {
				c := colours[side(float64(x)+(float64(i%n)+.5)/n, float64(y)+(float64(i/n)+.5)/n)]
				sum[0], sum[1], sum[2] = sum[0]+int(c.R), sum[1]+int(c.G), sum[2]+int(c.B)
			}
			out.SetRGBA(x, y, color.RGBA{uint8(sum[0] / (n * n)), uint8(sum[1] / (n * n)), uint8(sum[2] / (n * n)), 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// side says whose a point is: 0 the upper drop, 1 the lower one, 2 the S line.
// The upper head is round above the middle on the right of the upright axis, the
// lower head below the middle on the left of it.
func side(x, y float64) int {
	x, y = x-Side/2, y-Side/2
	top, bottom := math.Hypot(x, y+radius), math.Hypot(x, y-radius)
	if x >= 0 && math.Abs(top-radius) < line || x <= 0 && math.Abs(bottom-radius) < line {
		return 2
	}
	if top < radius || x < 0 && bottom >= radius {
		return 0
	}
	return 1
}

// at reads a tile. Past its sides and bottom the picture is mirrored, which
// carries shoulders and background on; past its top the edge is drawn out, so
// that no hair shows twice.
func at(m *image.RGBA, x, y int) color.RGBA {
	mirror := func(v int) int {
		if v < 0 {
			v = -v - 1
		}
		if v %= 2 * tile; v >= tile {
			v = 2*tile - 1 - v
		}
		return v
	}
	return m.RGBAAt(mirror(x), mirror(max(y, 0)))
}

func decode(raw []byte) (image.Image, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if size.Width < 1 || size.Height < 1 || size.Width > maxSource || size.Height > maxSource {
		return nil, errors.New("the picture has a size that cannot be used")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	return src, err
}

// photo fills dst with the middle square of src, never stretched.
func photo(dst *image.RGBA, src image.Image) {
	b := src.Bounds()
	w := min(b.Dx(), b.Dy())
	from := image.Rect(0, 0, w, w).Add(b.Min).Add(image.Pt((b.Dx()-w)/2, (b.Dy()-w)/2))
	// Over the white ground, so a see-through picture does not turn black.
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, from, xdraw.Over, nil)
}

var grounds = []color.RGBA{
	{0x2b, 0x5f, 0xd9, 0xff}, {0x0f, 0x7b, 0x6c, 0xff}, {0x8a, 0x3f, 0xb8, 0xff},
	{0xb8, 0x45, 0x2f, 0xff}, {0x4a, 0x55, 0x68, 0xff}, {0xa3, 0x2a, 0x5e, 0xff},
}

// initials fills dst with a plain colour and the person's first and last initial.
func initials(dst *image.RGBA, name string) error {
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	draw.Draw(dst, dst.Bounds(), image.NewUniform(grounds[sum%len(grounds)]), image.Point{}, draw.Src)
	parsed, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return err
	}
	text := letters(parsed, name)
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 128, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return err
	}
	defer face.Close()
	d := font.Drawer{Dst: dst, Src: image.White, Face: face}
	bounds, _ := d.BoundString(text)
	d.Dot = fixed.Point26_6{
		X: fixed.I(tile/2) - (bounds.Min.X+bounds.Max.X)/2,
		Y: fixed.I(tile/2) - (bounds.Min.Y+bounds.Max.Y)/2,
	}
	d.DrawString(text)
	return nil
}

// letters are up to two initials the font can draw, or "?".
func letters(f *sfnt.Font, name string) string {
	var buf sfnt.Buffer
	var first []rune
	for _, word := range strings.Fields(name) {
		for _, r := range word {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				continue
			}
			if i, err := f.GlyphIndex(&buf, r); err == nil && i != 0 {
				first = append(first, unicode.ToUpper(r))
			}
			break
		}
	}
	switch len(first) {
	case 0:
		return "?"
	case 1:
		return string(first)
	}
	return string([]rune{first[0], first[len(first)-1]})
}
