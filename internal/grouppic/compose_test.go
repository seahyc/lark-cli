package grouppic

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func solid(w, h int, c color.RGBA) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

func compose(t *testing.T, left, right Person) image.Image {
	t.Helper()
	raw, err := Compose(left, right)
	if err != nil {
		t.Fatal(err)
	}
	m, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Bounds().Dx() != Side || m.Bounds().Dy() != Side {
		t.Fatalf("size %v", m.Bounds())
	}
	return m
}

func at(m image.Image, x, y int) color.RGBA {
	return color.RGBAModel.Convert(m.At(x, y)).(color.RGBA)
}

func TestHalves(t *testing.T) {
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	m := compose(t, Person{Name: "Ann", Picture: solid(100, 100, red)}, Person{Name: "Bo", Picture: solid(300, 200, blue)})
	for _, p := range []struct {
		x    int
		want color.RGBA
	}{{10, red}, {310, red}, {320, color.RGBA{255, 255, 255, 255}}, {330, blue}, {630, blue}} {
		if got := at(m, p.x, 320); got != p.want {
			t.Errorf("at x=%d got %v, want %v", p.x, got, p.want)
		}
	}
}

func TestNoPictureShowsInitials(t *testing.T) {
	m := compose(t, Person{Name: "Rizky Prawira Negoro"}, Person{Name: "王", Picture: []byte("not a picture")})
	white := color.RGBA{255, 255, 255, 255}
	for side, from := range []int{0, half + gap} {
		ground, lit := at(m, from+5, 5), 0
		if ground == white {
			t.Errorf("half %d has no ground", side)
		}
		for x := from; x < from+half-gap; x++ {
			if at(m, x, 320) == white || at(m, x, 290) == white {
				lit++
			}
		}
		if lit == 0 {
			t.Errorf("half %d has no letters", side)
		}
	}
}
