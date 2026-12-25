package main

import "image"

const (
	// How much larger than its place on screen a photo is drawn, which is also
	// how much of it is out of view at any moment. More gives a faster pan.
	panOverscan = 0.06

	// Texture pixels per screen pixel. At 1, a slow pan makes fine detail pulse
	// between sharp and soft as it crosses pixel boundaries.
	panSupersampling = 1.8
)

// view is the part of a photo that is visible, in texture pixels.
type view struct{ x0, y0, x1, y1 float64 }

// panView returns the visible part of a photo of the given size. As progress
// goes from 0 to 1 it drifts mostly sideways, or the other way if reverse is set.
func panView(size image.Point, overscan, progress float64, reverse bool) view {
	progress = min(max(progress, 0), 1)
	if reverse {
		progress = 1 - progress
	}
	width, height := float64(size.X), float64(size.Y)
	visible := 1 / (1 + overscan)

	// Stay clear of the photo's edges: 5% to 95% across, 25% to 75% down.
	x := width * (1 - visible) * (0.05 + 0.9*progress)
	y := height * (1 - visible) * (0.25 + 0.5*progress)
	return view{x, y, x + width*visible, y + height*visible}
}
