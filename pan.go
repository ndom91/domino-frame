package main

import "image"

const (
	// How far a photo travels while it is shown, as a share of the screen's width.
	panDistance = 0.05

	// Texture pixels per screen pixel. At 1, a slow pan makes fine detail pulse
	// between sharp and soft as it crosses pixel boundaries.
	panSupersampling = 1.8
)

// view is the area that fills the screen, in a photo's texture pixels. It
// reaches beyond the photo wherever the screen stays black.
type view struct{ x0, y0, x1, y1 float64 }

// panView returns what the screen shows of a photo of the given size. As
// progress goes from 0 to 1, the photo travels the given number of screen pixels
// through its centered position, or the other way if reverse is set.
func panView(photo, screen image.Point, distance, progress float64, reverse bool) view {
	offset := (min(max(progress, 0), 1) - 0.5) * distance
	if reverse {
		offset = -offset
	}

	screenWidth, screenHeight := float64(screen.X), float64(screen.Y)
	scale := fitScale(photo, screen)
	width, height := float64(photo.X)*scale, float64(photo.Y)*scale
	var offsetX, offsetY float64
	switch {
	case screenWidth-width >= distance:
		offsetX = offset
	case screenHeight-height >= distance:
		offsetY = offset
	default:
		// It fills the screen. Enlarge it just enough to have room to move.
		offsetX = offset
		scale *= 1 + distance/width
		width, height = float64(photo.X)*scale, float64(photo.Y)*scale
	}

	x := -((screenWidth-width)/2 + offsetX) / scale
	y := -((screenHeight-height)/2 + offsetY) / scale
	return view{x, y, x + screenWidth/scale, y + screenHeight/scale}
}
