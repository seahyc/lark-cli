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
	red, blue, white := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 255, 255, 255}
	m := compose(t, Person{Name: "Ann", Picture: solid(100, 100, red)}, Person{Name: "Bo", Picture: solid(300, 200, blue)})
	for _, p := range []struct {
		x, y int
		want color.RGBA
	}{
		{10, 320, red}, {630, 320, blue}, // the two sides
		{360, 160, red}, {280, 480, blue}, // the S swings right at the top and left at the bottom
		{320, 320, white}, {375, 160, white}, {265, 480, white},
	} {
		if got := at(m, p.x, p.y); got != p.want {
			t.Errorf("at %d,%d got %v, want %v", p.x, p.y, got, p.want)
		}
	}
}

func TestNoPictureShowsInitials(t *testing.T) {
	m := compose(t, Person{Name: "Rizky Prawira Negoro"}, Person{Name: "王", Picture: []byte("not a picture")})
	white := color.RGBA{255, 255, 255, 255}
	for i, from := range []int{40, 400} {
		ground, lit := at(m, from, 100), 0
		if ground == white {
			t.Errorf("half %d has no ground", i)
		}
		for x := from; x < from+200; x++ {
			if at(m, x, 320) == white || at(m, x, 290) == white {
				lit++
			}
		}
		if lit == 0 {
			t.Errorf("half %d has no letters", i)
		}
	}
}
