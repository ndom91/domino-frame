package main

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"

	"fyne.io/fyne/v2"
	xdraw "golang.org/x/image/draw"
)

// decodeImage decodes a photo and downscales it once to fit the panel.
//
// Photos arrive up to 1920px wide from the web app's upload resize against a
// 1024x600 panel, so without this the GPU holds a texture with roughly three
// times more pixels than it can show -- and the crossfade blends both layers
// every frame, so there are two of them.
//
// Nothing is cropped: the whole photo stays visible, letterboxed by
// ImageFillContain where its aspect doesn't match the panel.
func decodeImage(path string, panel fyne.Size) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	decoded, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}

	// Before the window is laid out the panel size is unknown; keep full
	// resolution rather than guessing at a target.
	if panel.Width < 1 || panel.Height < 1 {
		return decoded, nil
	}

	source := decoded.Bounds()
	ratio := math.Min(
		float64(panel.Width)/float64(source.Dx()),
		float64(panel.Height)/float64(source.Dy()),
	)
	// Already small enough; upscaling here would only waste memory, since the
	// GPU can stretch it just as well.
	if ratio >= 1 {
		return decoded, nil
	}

	target := image.Rect(
		0, 0,
		int(math.Round(float64(source.Dx())*ratio)),
		int(math.Round(float64(source.Dy())*ratio)),
	)
	// CatmullRom is deliberate: it's the good kernel, and paying for it once per
	// photo is invisible against a 10s dwell. It is exactly what
	// ImageScaleSmooth was otherwise running on every single frame.
	out := image.NewRGBA(target)
	xdraw.CatmullRom.Scale(out, target, decoded, source, xdraw.Src, nil)
	return out, nil
}
