package main

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"

	"golang.org/x/image/draw"
)

// decodePhoto reads a photo and scales it down to fit within limit. Doing it
// once here, with a good filter, leaves the GPU little scaling to do. Smaller
// photos keep their size, since the GPU can stretch them just as well.
func decodePhoto(path string, limit image.Point) (*image.RGBA, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	photo, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}

	size := photo.Bounds().Size()
	scale := fitScale(size, limit)
	if scale >= 1 {
		// Scaling needs 32 bytes of scratch memory per pixel, so don't scale by 1.
		out := image.NewRGBA(image.Rectangle{Max: size})
		draw.Draw(out, out.Bounds(), photo, photo.Bounds().Min, draw.Src)
		return out, nil
	}
	out := image.NewRGBA(image.Rectangle{Max: scaled(size, scale)})
	draw.CatmullRom.Scale(out, out.Bounds(), photo, photo.Bounds(), draw.Src, nil)
	return out, nil
}

// fitScale returns the factor that makes size just fit within limit.
func fitScale(size, limit image.Point) float64 {
	return math.Min(float64(limit.X)/float64(size.X), float64(limit.Y)/float64(size.Y))
}

func scaled(size image.Point, factor float64) image.Point {
	return image.Pt(
		max(1, int(math.Round(float64(size.X)*factor))),
		max(1, int(math.Round(float64(size.Y)*factor))),
	)
}

// softenEdges fades the outer two pixels of a photo to black. A hard edge would
// jump from one screen pixel to the next as the photo moves.
func softenEdges(photo *image.RGBA) {
	size := photo.Bounds().Size()
	fade := func(x, y, thirds int) {
		pixel := photo.Pix[photo.PixOffset(x, y):][:4]
		for i := range pixel {
			pixel[i] = uint8(int(pixel[i]) * thirds / 3)
		}
	}
	for ring := range min(2, size.X/2, size.Y/2) {
		for x := ring; x < size.X-ring; x++ {
			fade(x, ring, ring+1)
			fade(x, size.Y-1-ring, ring+1)
		}
		for y := ring + 1; y < size.Y-1-ring; y++ {
			fade(ring, y, ring+1)
			fade(size.X-1-ring, y, ring+1)
		}
	}
}
