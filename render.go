package main

import (
	"image/color"
	"log"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// Window draws the slideshow and handles taps and keys.
type Window struct {
	slideshow *Slideshow
	app       fyne.App
	window    fyne.Window
	// Two stacked layers: imageBack holds the photo currently on screen, and
	// imageFront is the incoming one, faded in over the top.
	imageBack  *canvas.Image
	imageFront *canvas.Image
	imageFade  *fyne.Animation
	// Identifies the most recently requested photo, so a decode that finishes
	// after a newer one was asked for can be discarded.
	loadSeq atomic.Uint64
}

type tapZone struct {
	widget.BaseWidget
	onTapped func()
}

func newTapZone(onTapped func()) *tapZone {
	zone := &tapZone{onTapped: onTapped}
	zone.ExtendBaseWidget(zone)
	return zone
}

func (z *tapZone) Tapped(_ *fyne.PointEvent) {
	z.onTapped()
}

func (z *tapZone) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// How long one photo takes to dissolve into the next.
//
// This animates Translucency rather than geometry, which is the whole point:
// position and size are rounded to whole pixels by the painter
// (roundToPixelCoords in internal/painter/gl/draw.go), so any slow movement
// advances in visible one-pixel steps. Alpha reaches the shader as a float
// uniform with no rounding at all, so a fade this slow is genuinely continuous
// where a pan of the same duration could never be.
const crossfadeDuration = 1500 * time.Millisecond

func NewWindow(slideshow *Slideshow, windowed bool) *Window {
	w := &Window{slideshow: slideshow, app: app.New()}
	w.window = w.app.NewWindow("Domino Frame")

	// Fastest, not Smooth. Smooth makes Fyne run draw.CatmullRom.Scale on the
	// CPU every time the texture is invalidated (internal/painter/image.go),
	// which pinned the Pi to 2fps back when the animation invalidated it every
	// frame. Fastest returns the pixels untouched and lets the GPU scale; it
	// still filters with GL_LINEAR, so bilinear rather than nearest-neighbour.
	// decodeImage does one good CatmullRom pass per photo, so the GPU has
	// almost no scaling left to do.
	newLayer := func() *canvas.Image {
		layer := canvas.NewImageFromResource(nil)
		layer.FillMode = canvas.ImageFillContain
		layer.ScaleMode = canvas.ImageScaleFastest
		return layer
	}

	w.imageBack = newLayer()
	w.imageFront = newLayer()
	// Fully transparent until a crossfade runs.
	w.imageFront.Translucency = 1

	tapZones := container.NewGridWithColumns(2,
		newTapZone(func() { w.step(-1) }),
		newTapZone(func() { w.step(1) }),
	)
	w.window.SetPadded(false)
	w.window.SetContent(container.NewStack(
		canvas.NewRectangle(color.Black), w.imageBack, w.imageFront, tapZones,
	))
	w.window.SetFullScreen(!windowed)
	w.window.Canvas().SetOnTypedKey(func(event *fyne.KeyEvent) {
		switch event.Name {
		case fyne.KeyLeft:
			w.step(-1)
		case fyne.KeyRight:
			w.step(1)
		case fyne.KeyEscape:
			w.app.Quit()
		}
	})
	return w
}

// Run shows the window and blocks until it is closed.
func (w *Window) Run() {
	go func() {
		for now := range time.Tick(200 * time.Millisecond) {
			if w.slideshow.Due(now) {
				fyne.DoAndWait(func() { w.step(1) })
			}
		}
	}()
	w.window.ShowAndRun()
}

// step moves the slideshow and shows the photo it lands on.
func (w *Window) step(by int) {
	// Always runs on Fyne's main goroutine, so the canvas can be read here, but
	// nothing slow may happen here.
	path := w.slideshow.Step(time.Now(), by)
	if path == "" {
		return
	}
	panel := w.window.Canvas().Size()

	// Decode off the render thread. Doing it inline froze the outgoing photo for
	// a few hundred milliseconds before every transition, since decode plus the
	// CatmullRom downscale is the most expensive thing per slide.
	//
	// The sequence number discards a decode that finished after a newer one was
	// requested: tapping through photos quickly starts several, and they do not
	// necessarily complete in order.
	seq := w.loadSeq.Add(1)

	go func() {
		// Decoded rather than handed to Fyne as a path: canvas.Image.Refresh calls
		// updateReader, which does os.Open on File and decodes again, and the
		// crossfade refreshes every frame.
		decoded, err := decodeImage(path, panel)
		if err != nil {
			log.Printf("Failed to decode %s: %v", path, err)
			return
		}

		fyne.Do(func() {
			if w.loadSeq.Load() != seq {
				return // superseded while decoding
			}

			// File must stay empty: updateReader checks it before Image and would
			// otherwise keep hitting the disk.
			w.imageFront.File = ""
			w.imageFront.Resource = nil
			w.imageFront.Image = decoded
			w.imageFront.Translucency = 1
			w.imageFront.Refresh()

			w.startCrossfade()
		})
	}()
}

// startCrossfade dissolves imageFront in over imageBack, then promotes it.
func (w *Window) startCrossfade() {
	if w.imageFade != nil {
		w.imageFade.Stop()
	}

	incoming := w.imageFront.Image

	w.imageFade = fyne.NewAnimation(crossfadeDuration, func(progress float32) {
		w.imageFront.Translucency = float64(1 - progress)
		// Translucency alone marks nothing dirty, so ask for a refresh.
		canvas.Refresh(w.imageFront)

		if progress < 1 {
			return
		}

		// Promote the finished photo to the back layer and park the front one
		// transparent again, ready for the next arrival. The runner guarantees a
		// final Tick(1.0) (internal/animation/runner.go), so this always runs.
		w.imageBack.File = ""
		w.imageBack.Resource = nil
		w.imageBack.Image = incoming
		w.imageBack.Refresh()

		w.imageFront.Translucency = 1
		canvas.Refresh(w.imageFront)
	})
	w.imageFade.Curve = fyne.AnimationEaseInOut
	w.imageFade.Start()
}
