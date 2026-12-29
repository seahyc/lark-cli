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

func pixel(m image.Image, x, y int) color.RGBA {
	return color.RGBAModel.Convert(m.At(x, y)).(color.RGBA)
}

func TestYinAndYang(t *testing.T) {
	red, blue, white := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 255, 255, 255}
	m := compose(t, Person{Name: "Ann", Picture: solid(100, 100, red)}, Person{Name: "Bo", Picture: solid(300, 200, blue)})
	for _, p := range []struct {
		x, y int
		want color.RGBA
	}{
		{320, 160, red}, {320, 480, blue}, // the two heads
		{40, 320, red}, {600, 320, blue}, // the tails
		{320, 320, white}, {480, 160, white}, {160, 480, white}, // the S
	} {
		if got := pixel(m, p.x, p.y); got != p.want {
			t.Errorf("at %d,%d got %v, want %v", p.x, p.y, got, p.want)
		}
	}
}

func TestNoPictureShowsInitials(t *testing.T) {
	m := compose(t, Person{Name: "Rizky Prawira Negoro"}, Person{Name: "王", Picture: []byte("not a picture")})
	white := color.RGBA{255, 255, 255, 255}
	for drop, y := range []int{180, 460} { // the middle of each tile
		if pixel(m, 320, y-90) == white {
			t.Errorf("drop %d has no ground", drop)
		}
		lit := 0
		for x := 230; x < 410; x++ {
			if pixel(m, x, y) == white || pixel(m, x, y-30) == white {
				lit++
			}
		}
		if lit == 0 {
			t.Errorf("drop %d has no letters", drop)
		}
	}
}
