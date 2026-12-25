package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestPanMovesEvenlyAndStaysInsideThePhoto(t *testing.T) {
	size := image.Pt(1954, 1145)
	for _, reverse := range []bool{false, true} {
		const steps = 1000
		previous := panView(size, panOverscan, 0, reverse)
		first := panView(size, panOverscan, 1.0/steps, reverse).x0 - previous.x0
		if first == 0 || (first < 0) != reverse {
			t.Fatalf("reverse=%v: moves by %v", reverse, first)
		}
		for i := 1; i <= steps; i++ {
			v := panView(size, panOverscan, float64(i)/steps, reverse)
			if moved := v.x0 - previous.x0; math.Abs(moved-first) > 1e-6 {
				t.Fatalf("step %d moves by %v, want %v", i, moved, first)
			}
			if v.x0 < 0 || v.y0 < 0 || v.x1 > float64(size.X) || v.y1 > float64(size.Y) {
				t.Fatalf("step %d shows %+v, outside %v", i, v, size)
			}
			previous = v
		}
	}
}

func TestWithoutPanTheWholePhotoIsVisible(t *testing.T) {
	for _, progress := range []float64{0, 0.5, 1} {
		if got := panView(image.Pt(800, 600), 0, progress, false); got != (view{0, 0, 800, 600}) {
			t.Fatalf("at %v = %+v, want the whole photo", progress, got)
		}
	}
}

func TestDecodePhotoFitsTheLimitWithoutEnlarging(t *testing.T) {
	for _, test := range []struct{ size, want image.Point }{
		{image.Pt(400, 200), image.Pt(100, 50)},
		{image.Pt(200, 400), image.Pt(50, 100)},
		{image.Pt(60, 40), image.Pt(60, 40)},
	} {
		path := filepath.Join(t.TempDir(), "photo.png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, image.NewGray(image.Rectangle{Max: test.size})); err != nil {
			t.Fatal(err)
		}
		file.Close()

		photo, err := decodePhoto(path, image.Pt(100, 100))
		if err != nil {
			t.Fatal(err)
		}
		if got := photo.Bounds().Size(); got != test.want {
			t.Fatalf("%v became %v, want %v", test.size, got, test.want)
		}
	}
}
