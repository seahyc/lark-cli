// Package grouppic draws the picture of a private group of three (the owner, the
// bot and one colleague): the colleague's profile picture on the left, the
// owner's on the right, with a gentle S between them as in yin and yang.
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
	half = Side / 2
	bend = 55 // how far the S swings from the middle
	line = 4  // half the width of the white S
	// maxSource keeps a huge picture from using up the memory.
	maxSource = 4096
)

// Person is one half. Without a Picture (or with one that cannot be read), the
// half shows their initials.
type Person struct {
	Name    string
	Picture []byte
}

// Compose returns the group picture as a PNG.
func Compose(left, right Person) ([]byte, error) {
	var squares [2]*image.RGBA
	for i, p := range []Person{left, right} {
		squares[i] = image.NewRGBA(image.Rect(0, 0, Side, Side))
		draw.Draw(squares[i], squares[i].Bounds(), image.White, image.Point{}, draw.Src)
		if src, err := decode(p.Picture); err == nil {
			photo(squares[i], src)
			continue
		}
		// The circle cuts off the outer edge, so the letters sit a little inwards.
		if err := initials(squares[i], p.Name, Side/2+12*(1-2*i)); err != nil {
			return nil, err
		}
	}
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	out := image.NewRGBA(image.Rect(0, 0, Side, Side))
	const n = 3 // samples each way, to smooth the S
	for y := range Side {
		for x := range Side {
			// Each square is moved so that its middle, and the face, is in the middle of its half.
			colours := [3]color.RGBA{squares[0].RGBAAt(x+half/2, y), squares[1].RGBAAt(x-half/2, y), white}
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

// side says whose a point is: 0 the left person's, 1 the right one's, 2 the S
// line, which bulges right at the top and left at the bottom.
func side(x, y float64) int {
	phase := 2 * math.Pi * y / Side
	edge := half + bend*math.Sin(phase)
	slope := bend * 2 * math.Pi / Side * math.Cos(phase)
	switch from := (x - edge) / math.Hypot(1, slope); { // across the line, not along the row
	case from <= -line:
		return 0
	case from >= line:
		return 1
	}
	return 2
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

// initials fills dst with a plain colour and the person's first and last initial,
// centred at x.
func initials(dst *image.RGBA, name string, x int) error {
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
		X: fixed.I(x) - (bounds.Min.X+bounds.Max.X)/2,
		Y: fixed.I(Side/2) - (bounds.Min.Y+bounds.Max.Y)/2,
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
