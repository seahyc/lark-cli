// Package grouppic draws the picture of a private group of three (the owner, the
// bot and one colleague): the colleague's profile picture on the left, the
// owner's on the right.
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
	gap  = 8 // the white line between the two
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
	out := image.NewRGBA(image.Rect(0, 0, Side, Side))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	for i, p := range []Person{left, right} {
		box := image.Rect(i*half, 0, (i+1)*half, Side)
		if i == 0 {
			box.Max.X -= gap / 2
		} else {
			box.Min.X += gap / 2
		}
		if src, err := decode(p.Picture); err == nil {
			photo(out, box, src)
		} else if err := initials(out, box, p.Name); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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

// photo fills box with the middle of src: the picture is scaled to cover the
// full height and only its sides are cut, never stretched.
func photo(dst *image.RGBA, box image.Rectangle, src image.Image) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w*box.Dy() > h*box.Dx() {
		w = h * box.Dx() / box.Dy()
	} else {
		h = w * box.Dy() / box.Dx()
	}
	from := image.Rect(0, 0, w, h).Add(b.Min).Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2))
	// Over the white ground, so a see-through picture does not turn black.
	xdraw.CatmullRom.Scale(dst, box, src, from, xdraw.Over, nil)
}

var grounds = []color.RGBA{
	{0x2b, 0x5f, 0xd9, 0xff}, {0x0f, 0x7b, 0x6c, 0xff}, {0x8a, 0x3f, 0xb8, 0xff},
	{0xb8, 0x45, 0x2f, 0xff}, {0x4a, 0x55, 0x68, 0xff}, {0xa3, 0x2a, 0x5e, 0xff},
}

// initials fills box with a plain colour and the person's first and last initial.
func initials(dst *image.RGBA, box image.Rectangle, name string) error {
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	draw.Draw(dst, box, image.NewUniform(grounds[sum%len(grounds)]), image.Point{}, draw.Src)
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
	// The circle cuts off the outer edge, so the letters sit a little inwards.
	centre := box.Min.X + box.Dx()/2
	if box.Min.X == 0 {
		centre += 12
	} else {
		centre -= 12
	}
	d := font.Drawer{Dst: dst, Src: image.White, Face: face}
	bounds, _ := d.BoundString(text)
	d.Dot = fixed.Point26_6{
		X: fixed.I(centre) - (bounds.Min.X+bounds.Max.X)/2,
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
