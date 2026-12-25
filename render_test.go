package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var testScreen = image.Pt(1024, 600)

// onScreen returns where the photo's edges are on screen.
func onScreen(v view, photo image.Point) (left, top, right, bottom float64) {
	scale := float64(testScreen.X) / (v.x1 - v.x0)
	return -v.x0 * scale, -v.y0 * scale, (float64(photo.X) - v.x0) * scale, (float64(photo.Y) - v.y0) * scale
}

func TestPanMovesTheWholePhotoEvenly(t *testing.T) {
	const distance, steps = 50.0, 1000
	for name, photo := range map[string]image.Point{
		"landscape": {1620, 1080}, "portrait": {810, 1080}, "panorama": {1800, 600},
	} {
		for _, reverse := range []bool{false, true} {
			x0, y0, _, _ := onScreen(panView(photo, testScreen, distance, 0, reverse), photo)
			previous := x0 + y0
			want := distance / steps
			if reverse {
				want = -want
			}
			for i := 1; i <= steps; i++ {
				left, top, right, bottom := onScreen(panView(photo, testScreen, distance, float64(i)/steps, reverse), photo)
				if moved := left + top - previous; math.Abs(moved-want) > 1e-6 {
					t.Fatalf("%s: step %d moves by %v, want %v", name, i, moved, want)
				}
				if left < -1e-6 || top < -1e-6 || right > 1024+1e-6 || bottom > 600+1e-6 {
					t.Fatalf("%s: step %d puts the photo at %v,%v-%v,%v, partly off screen", name, i, left, top, right, bottom)
				}
				previous = left + top
			}
		}
	}
}

func TestPanNeverUncoversAPhotoThatFillsTheScreen(t *testing.T) {
	photo := image.Pt(2048, 1200)
	for _, progress := range []float64{0, 0.5, 1} {
		left, top, right, bottom := onScreen(panView(photo, testScreen, 50, progress, false), photo)
		if left > 1e-6 || top > 1e-6 || right < 1024-1e-6 || bottom < 600-1e-6 {
			t.Fatalf("at %v the photo covers only %v,%v-%v,%v", progress, left, top, right, bottom)
		}
	}
}

func TestWithoutPanThePhotoIsCentered(t *testing.T) {
	photo := image.Pt(1620, 1080)
	for _, progress := range []float64{0, 0.5, 1} {
		left, top, right, bottom := onScreen(panView(photo, testScreen, 0, progress, false), photo)
		if math.Abs(left-62) > 1e-6 || math.Abs(top) > 1e-6 || math.Abs(right-962) > 1e-6 || math.Abs(bottom-600) > 1e-6 {
			t.Fatalf("at %v = %v,%v-%v,%v, want 62,0-962,600", progress, left, top, right, bottom)
		}
	}
}

func TestSoftenEdgesFadesOnlyTheOuterTwoPixels(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 7, 6))
	for i := range photo.Pix {
		photo.Pix[i] = 240
	}
	softenEdges(photo)
	for y := range 6 {
		for x := range 7 {
			want := uint8(240)
			switch min(x, y, 6-x, 5-y) {
			case 0:
				want = 80
			case 1:
				want = 160
			}
			if got := photo.RGBAAt(x, y).R; got != want {
				t.Fatalf("pixel %d,%d = %d, want %d", x, y, got, want)
			}
		}
	}
	softenEdges(image.NewRGBA(image.Rect(0, 0, 1, 1))) // must not panic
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
